// composer-harness: evaluates one anarchy program with fixed runtime variables
// and prints the numeric `result` variable. Built against the vendored
// anarchy_core; used by internal/sender contract tests (TEST_COMPOSER_CORE=1).
//
// Usage: composer-harness --expr '<prog>' --x N [--time T] [--random R]
// Prints the float value of variable `result`, or exits 1 with the error text.

use anarchy_core::{parse, ExecutionContext, ScopeFlow, Value, VariableKey};
use std::rc::Rc;
use std::sync::Mutex;

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let mut expr = String::new();
    let mut x: f32 = 0.0;
    let mut time: f32 = 0.0;
    let mut random: f32 = 0.0;
    let mut i = 1;
    while i < args.len() {
        match args[i].as_str() {
            "--expr" if i + 1 < args.len() => { expr = args[i + 1].clone(); i += 2; }
            "--x" if i + 1 < args.len() => { x = args[i + 1].parse().unwrap_or(0.0); i += 2; }
            "--time" if i + 1 < args.len() => { time = args[i + 1].parse().unwrap_or(0.0); i += 2; }
            "--random" if i + 1 < args.len() => { random = args[i + 1].parse().unwrap_or(0.0); i += 2; }
            other => { eprintln!("unknown arg: {other}"); std::process::exit(2); }
        }
    }
    if expr.is_empty() {
        eprintln!("usage: composer-harness --expr '<prog>' --x N [--time T] [--random R]");
        std::process::exit(2);
    }

    // Mimic blinkenlite-cli/anarchy_web registration order exactly.
    let mut context = ExecutionContext::default();
    let xi = context.register(VariableKey { name: "x".into(), scope: "".into() });
    let yi = context.register(VariableKey { name: "y".into(), scope: "".into() });
    let ti = context.register(VariableKey { name: "time".into(), scope: "".into() });
    let ri = context.register(VariableKey { name: "random".into(), scope: "".into() });
    let ctx = Rc::new(Mutex::new(context));
    let parsed = match parse(ctx.clone(), &expr) {
        Ok(p) => p,
        Err(e) => { eprintln!("PARSE ERROR: {e:?}"); std::process::exit(1); }
    };
    let mut context = Rc::try_unwrap(ctx).unwrap().into_inner().unwrap();
    context.set(xi, Value::Number(x));
    context.set(yi, Value::Number(0.0));
    context.set(ti, Value::Number(time));
    context.set(ri, Value::Number(random));

    match anarchy_core::execute(&mut context, &parsed) {
        ScopeFlow::Continue | ScopeFlow::Return(_) => {}
        ScopeFlow::Error(e) => { eprintln!("RUNTIME ERROR: {e}"); std::process::exit(1); }
    }

    // Read `result` from the context display dump.
    let disp = format!("{context}");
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
    eprintln!("NO RESULT VAR IN: {disp}");
    std::process::exit(1);
}