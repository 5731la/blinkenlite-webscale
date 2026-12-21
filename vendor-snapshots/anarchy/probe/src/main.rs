// Probe: verify anarchy floor-division and modulo semantics for the composer.
use anarchy_core::{parse, ExecutionContext, ScopeFlow, Value, VariableKey};
use std::rc::Rc;
use std::sync::Mutex;

fn eval_one(code: &str, x: f32) -> Result<f32, String> {
    // Mimic blinkenlite-cli/anarchy_web: register runtime vars BEFORE parse.
    let mut context = ExecutionContext::default();
    let xi = context.register(VariableKey { name: "x".into(), scope: "".into() });
    let yi = context.register(VariableKey { name: "y".into(), scope: "".into() });
    let ti = context.register(VariableKey { name: "time".into(), scope: "".into() });
    let ri = context.register(VariableKey { name: "random".into(), scope: "".into() });
    let ctx = Rc::new(Mutex::new(context));
    let parsed = parse(ctx.clone(), code).map_err(|e| format!("{e:?}"))?;
    let mut context = Rc::try_unwrap(ctx).unwrap().into_inner().unwrap();
    context.set(xi, Value::Number(x));
    context.set(yi, Value::Number(0.0));
    context.set(ti, Value::Number(0.0));
    context.set(ri, Value::Number(0.0));
    match anarchy_core::execute(&mut context, &parsed) {
        ScopeFlow::Continue => {}
        ScopeFlow::Return(v) => return Ok(match v { Value::Number(n) => n, _ => return Err("non-number return".into()) }),
        ScopeFlow::Error(e) => return Err(format!("runtime: {e}")),
    }
    // Read result via Display dump of context (all registered vars).
    let disp = format!("{context}");
    for part in disp.trim_start_matches('{').trim_end_matches('}').split(", ") {
        if let Some((k, v)) = part.split_once(" = ") {
            let k = k.rsplit(':').next().unwrap_or(k);
            if k == "result" || k == "out" {
                if let Some(rest) = v.strip_prefix("Number(").and_then(|s| s.strip_suffix(')')) {
                    return rest.parse::<f32>().map_err(|e| format!("{e} for {disp}"));
                }
            }
        }
    }
    Err(format!("no result var in {disp}"))
}

fn main() {
    let cases: Vec<(&str, f32, f32)> = vec![
        // floor division via & big-literal cast (the composer trick)
        ("result = x / 56; result = result & 4294967295;", 100.0, 1.0),
        ("result = x / 56; result = result & 4294967295;", 55.9, 0.0),
        ("result = x / 56; result = result & 4294967295;", 56.0, 1.0),
        ("result = x / 56; result = result & 4294967295;", 111.9, 1.0),
        ("result = x / 56; result = result & 4294967295;", 1031.0, 18.0),
        ("result = x / 56; result = result & 4294967295;", 0.0, 0.0),
        // plain division stays fractional
        ("result = x / 56;", 100.0, 1.7857142),
        // modulo on integers
        ("result = x % 7;", 10.0, 3.0),
        // col = x - row*W pattern with mask
        ("row = (x / 56) & 4294967295; result = x - row * 56;", 100.0, 44.0),
        // large value near u32 boundary
        ("result = x / 1; result = result & 4294967295;", 1031.5, 1031.0),
        // negative input through the mask (documents wrap behavior)
        ("result = x / 56; result = result & 4294967295;", -1.0, -1.0),
    ];
    let mut pass = 0;
    for (code, x, want) in &cases {
        match eval_one(code, *x) {
            Ok(got) => {
                let ok = (got - *want).abs() < 0.01;
                println!("x={x:>8} => {got:>14.4} (want ~{want:>14.4}) {}", if ok { "OK" } else { "FAIL" });
                if ok { pass += 1 }
            }
            Err(e) => println!("x={x:>8} => ERR {e}"),
        }
    }
    println!("PASS {}/{}", pass, cases.len());
}