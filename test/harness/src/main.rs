// composer-harness: evaluates anarchy programs and reports errors with line/column.
// Two modes:
//   --expr '<prog>' --x N [--time T] [--random R]  — single-expression mode (test contract)
//   --program '<file>' [--frames N] [--width W]     — multi-frame runtime test
// In program mode, runs N frames over a width×height grid mimicking blinkenlite-cli
// semantics (time = 1000*frame/27, x = flat LED index). Reports first error with
// full Location info (line:col to line:col) and exits 1 on failure, 0 on success.

use anarchy_core::{parse, ExecutionContext, ScopeFlow, Value, VariableKey};
use std::rc::Rc;
use std::sync::Mutex;

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let mut mode = "expr";
    let mut expr_or_file = String::new();
    let mut x_val: f32 = 0.0;
    let mut time_val: f32 = 0.0;
    let mut random_val: f32 = 0.0;
    let mut frames: u32 = 100;
    let mut width: u32 = 56;
    let mut i = 1;
    while i < args.len() {
        match args[i].as_str() {
            "--program" => { mode = "program"; if i + 1 < args.len() { expr_or_file = args[i + 1].clone(); i += 2; } else { eprintln!("--program requires a file path"); std::process::exit(2); } }
            "--frames" => { if i + 1 < args.len() { frames = args[i + 1].parse().unwrap_or(100); i += 2; } else { i += 1; } }
            "--width" => { if i + 1 < args.len() { width = args[i + 1].parse().unwrap_or(56); i += 2; } else { i += 1; } }
            "--expr" => { mode = "expr"; if i + 1 < args.len() { expr_or_file = args[i + 1].clone(); i += 2; } else { eprintln!("--expr requires an argument"); std::process::exit(2); } }
            "--x" => { if i + 1 < args.len() { x_val = args[i + 1].parse().unwrap_or(0.0); i += 2; } else { i += 1; } }
            "--time" => { if i + 1 < args.len() { time_val = args[i + 1].parse().unwrap_or(0.0); i += 2; } else { i += 1; } }
            "--random" => { if i + 1 < args.len() { random_val = args[i + 1].parse().unwrap_or(0.0); i += 2; } else { i += 1; } }
            other => { eprintln!("unknown arg: {other}"); std::process::exit(2); }
        }
    }

    match mode {
        "expr" => run_expr_mode(&expr_or_file, x_val, time_val, random_val),
        "program" => run_program_mode(&expr_or_file, frames, width),
        _ => { eprintln!("unknown mode"); std::process::exit(2); }
    }
}

fn run_expr_mode(expr: &str, x: f32, time: f32, random: f32) {
    if expr.is_empty() {
        eprintln!("usage: composer-harness --expr '<prog>' --x N [--time T] [--random R]");
        std::process::exit(2);
    }
    let ctx_rc = Rc::new(Mutex::new(ExecutionContext::default()));
    // Expr mode includes y for backward compat with compose_test contract tests.
    register_builtins(&ctx_rc, true);
    let parsed = match parse(ctx_rc.clone(), expr) {
        Ok(p) => p,
        Err(e) => { eprintln!("PARSE_ERROR:{}:{}", location_from_parse_err(&e), e); std::process::exit(1); }
    };
    let mut ctx = Rc::try_unwrap(ctx_rc).unwrap().into_inner().unwrap();
    set_vars(&mut ctx, "x", x);
    set_vars(&mut ctx, "y", 0.0);
    set_vars(&mut ctx, "time", time);
    set_vars(&mut ctx, "random", random);

    match anarchy_core::execute(&mut ctx, &parsed) {
        ScopeFlow::Continue | ScopeFlow::Return(_) => {}
        ScopeFlow::Error(e) => { eprintln!("RUNTIME_ERROR:{}:{}", location_from_err(&e), e); std::process::exit(1); }
    }

    let disp = format!("{ctx}");
    for part in disp.trim_start_matches('{').trim_end_matches('}').split(", ") {
        if let Some((k, v)) = part.split_once(" = ") {
            let k = k.rsplit(':').next().unwrap_or(k);
            if k == "result" {
                if let Some(rest) = v.strip_prefix("Number(").and_then(|s| s.strip_suffix(')')) {
                    println!("{rest}");
                    return;
                }
            }
        }
    }
    eprintln!("NO_RESULT_VAR:{disp}");
    std::process::exit(1);
}

fn run_program_mode(file_path: &str, frames: u32, width: u32) {
    let code = match std::fs::read_to_string(file_path) {
        Ok(c) => c,
        Err(e) => { eprintln!("READ_ERROR:{file_path}:{e}"); std::process::exit(2); }
    };

    let ctx_rc = Rc::new(Mutex::new(ExecutionContext::default()));
    // Device fidelity: blinkenlite-cli does NOT register y.
    register_builtins(&ctx_rc, false);

    let parsed = match parse(ctx_rc.clone(), &code) {
        Ok(p) => p,
        Err(e) => {
            eprintln!("PARSE_ERROR:{}:{}", location_from_parse_err(&e), e);
            std::process::exit(1);
        }
    };

    let height = ((1032u32 + width - 1) / width) as u32;
    let mut ctx = Rc::try_unwrap(ctx_rc).unwrap().into_inner().unwrap();

    // Mimic blinkenlite-cli: time = 1000 * frame / 27, iterate x across full strip.
    for frame in 0..frames {
        let time_val = 1000.0 * frame as f32 / 27.0;
        for px in 0..1032 {
            let x_val = px as f32;
            let _y_val = if width > 0 { (px / width) as f32 } else { 0.0 };
            set_vars(&mut ctx, "x", x_val);
            set_vars(&mut ctx, "time", time_val);

            match anarchy_core::execute(&mut ctx, &parsed) {
                ScopeFlow::Continue | ScopeFlow::Return(_) => {}
                ScopeFlow::Error(e) => {
                    eprintln!("RUNTIME_ERROR:FRAME={}:{}:{}:{}", frame, px, location_from_err(&e), e);
                    std::process::exit(1);
                }
            }
        }
    }
    println!("OK:{}FRAMES:{}WIDTH", frames, width);
    let _ = height; // suppress unused warning
}

fn register_builtins(ctx: &Rc<Mutex<ExecutionContext>>, include_y: bool) {
    let mut c = ctx.lock().unwrap();
    let names: &[&str] = if include_y {
        &["r", "g", "b", "x", "y", "time", "random"]
    } else {
        // Device fidelity: blinkenlite-cli does NOT register y.
        &["r", "g", "b", "x", "time", "random"]
    };
    for name in names {
        c.register(VariableKey { name: (*name).to_string(), scope: "".into() });
    }
}

fn set_vars(ctx: &mut ExecutionContext, name: &str, val: f32) {
    let key = VariableKey { name: name.into(), scope: "".into() };
    if let Ok(id) = ctx.get_identifier(key) {
        ctx.set(id, Value::Number(val));
    }
}

fn location_from_err(err: &anarchy_core::LanguageError) -> String {
    match &err.location {
        Some(loc) => format!("{}:{}", loc.start_line, loc.start_column),
        None => "?".to_string(),
    }
}

fn location_from_parse_err(err: &anarchy_core::ParseError) -> String {
    use anarchy_core::pest::error::LineColLocation;
    match err {
        anarchy_core::ParseError::LanguageError(le) => location_from_lang_err(le),
        anarchy_core::ParseError::PestError(pe) => match &pe.line_col {
            LineColLocation::Pos((l, c)) => format!("{}:{}", l, c),
            LineColLocation::Span((sl, sc), (el, ec)) => format!("{}:{}-{}:{}", sl, sc, el, ec),
        },
    }
}

fn location_from_lang_err(err: &anarchy_core::LanguageError) -> String {
    match &err.location {
        Some(loc) => format!("{}:{}", loc.start_line, loc.start_column),
        None => "?".to_string(),
    }
}