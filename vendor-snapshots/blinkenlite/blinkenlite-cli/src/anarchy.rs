use anyhow::Context;
use std::io::Read;
use std::rc::Rc;
use std::sync::Mutex;

use anarchy_core::{ExecutionContext, UntrackedValue, Value, VariableKey, parse};
use blinkenlite_types::PIXEL_COUNT;
use itertools::{IntoChunks, Itertools};

use crate::FRAME_LENGTH;

pub fn run_anarchy(
    file: impl Read,
) -> anyhow::Result<IntoChunks<impl Iterator<Item = anyhow::Result<u8>>>> {
    let code = std::io::read_to_string(file).context("Read anarchy code")?;
    let mut context = ExecutionContext::default();

    let r_identifier = context.register(VariableKey {
        name: "r".to_string(),
        scope: "".to_string(),
    });
    let g_identifier = context.register(VariableKey {
        name: "g".to_string(),
        scope: "".to_string(),
    });
    let b_identifier = context.register(VariableKey {
        name: "b".to_string(),
        scope: "".to_string(),
    });
    let time_identifier = context.register(VariableKey {
        name: "time".to_string(),
        scope: "".to_string(),
    });
    let random_identifier = context.register(VariableKey {
        name: "random".to_string(),
        scope: "".to_string(),
    });
    let x_identifier = context.register(VariableKey {
        name: "x".to_string(),
        scope: "".to_string(),
    });

    let context = Rc::new(Mutex::new(context));
    let parsed_language = parse(context.clone(), &code).unwrap();
    let mut context = Rc::try_unwrap(context).unwrap().into_inner().unwrap();
    let random: f32 = rand::random();

    Ok((0..)
        .into_iter()
        .flat_map(move |time| (0..PIXEL_COUNT).into_iter().map(move |x| (x, time)))
        .map(move |(x, time)| {
            context.set(time_identifier, Value::Number(1000.0 * time as f32 / 27.0));
            context.set(random_identifier, Value::Number(random));
            context.set(x_identifier, Value::Number(x as f32));
            Result::from(anarchy_core::execute(&mut context, &parsed_language))
                .concretize()
                .context("Executing anarchy code")?;

            let r: f32 = context
                .unattributed_get(r_identifier)
                .map(UntrackedValue)
                .and_then(f32::try_from)
                .concretize()
                .context("Get R")?;

            let g: f32 = context
                .unattributed_get(g_identifier)
                .map(UntrackedValue)
                .and_then(f32::try_from)
                .concretize()
                .context("Get G")?;

            let b: f32 = context
                .unattributed_get(b_identifier)
                .map(UntrackedValue)
                .and_then(f32::try_from)
                .concretize()
                .context("Get B")?;

            Ok([
                r as u8, g as u8,
                b as u8,
                // u8::try_from(r).context("R out of range")?,
                // u8::try_from(g).context("G out of range")?,
                // u8::try_from(b).context("B out of range")?,
            ]
            .into_iter())
        })
        .flatten_ok()
        .chunks(FRAME_LENGTH))
}

trait ConcretizeableError<T> {
    fn concretize(self) -> Result<T, anyhow::Error>;
}

impl<T, E: std::error::Error> ConcretizeableError<T> for Result<T, E> {
    fn concretize(self) -> Result<T, anyhow::Error> {
        self.map_err(|err| anyhow::anyhow!("{err}"))
    }
}
