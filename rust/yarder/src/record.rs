use crate::{ConnectError, proto::LogReq};

/// Squelch parses `ts` as a Go time.Time and `level` as a Zap level. Normalize
/// only remote data, retaining tracing's structured fields and span context.
pub(crate) fn prepare(mut record: LogReq) -> Result<LogReq, ConnectError> {
    let mut event: serde_json::Map<String, serde_json::Value> =
        serde_json::from_slice(&record.data).map_err(|err| {
            ConnectError::invalid_argument(format!("invalid Yarder JSON record: {err}"))
        })?;
    if !event.contains_key("ts")
        && let Some(timestamp) = event.remove("timestamp")
    {
        event.insert("ts".into(), timestamp);
    }
    if !event
        .get("ts")
        .is_some_and(|time| time.as_str().is_some_and(|time| !time.is_empty()))
    {
        return Err(ConnectError::invalid_argument(
            "Yarder JSON record requires a string timestamp or ts",
        ));
    }
    let level = match event.get("level").and_then(|level| level.as_str()) {
        Some(level) => match level.to_ascii_lowercase().as_str() {
            "trace" | "debug" => "debug",
            "info" => "info",
            "warn" => "warn",
            "error" => "error",
            "dpanic" => "dpanic",
            "panic" => "panic",
            "fatal" => "fatal",
            _ => {
                return Err(ConnectError::invalid_argument(
                    "unsupported Yarder log level",
                ));
            }
        },
        None => {
            return Err(ConnectError::invalid_argument(
                "Yarder JSON record requires a string level",
            ));
        }
    };
    event.insert("level".into(), level.into());
    if !event.contains_key("msg")
        && let Some(fields) = event
            .get_mut("fields")
            .and_then(serde_json::Value::as_object_mut)
        && let Some(message) = fields.remove("message")
    {
        event.insert("msg".into(), message);
    }
    record.data = serde_json::to_vec(&event).map_err(|err| {
        ConnectError::invalid_argument(format!("invalid Yarder JSON record: {err}"))
    })?;
    Ok(record)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn promotes_tracing_message_and_preserves_other_fields() {
        let data = br#"{"timestamp":"2026-12-14T12:00:00Z","level":"INFO","fields":{"message":"listening","answer":7}}"#;
        let record = prepare(LogReq {
            data: data.to_vec(),
            ..Default::default()
        })
        .unwrap();
        assert_eq!(
            serde_json::from_slice::<serde_json::Value>(&record.data).unwrap(),
            serde_json::json!({
                "ts": "2026-12-14T12:00:00Z",
                "level": "info",
                "msg": "listening",
                "fields": {"answer": 7}
            })
        );
    }

    #[test]
    fn preserves_zap_records_and_rejects_missing_or_invalid_metadata() {
        let data = br#"{"ts":"2026-12-14T12:00:00Z","level":"info","msg":"hello"}"#;
        let record = prepare(LogReq {
            data: data.to_vec(),
            ..Default::default()
        })
        .unwrap();
        assert_eq!(
            serde_json::from_slice::<serde_json::Value>(&record.data).unwrap(),
            serde_json::from_slice::<serde_json::Value>(data).unwrap()
        );
        for data in [
            "not JSON",
            "[]",
            "{}",
            r#"{"timestamp":null,"level":"INFO"}"#,
            r#"{"timestamp":"2026-12-14T12:00:00Z","level":"INVALID"}"#,
        ] {
            assert!(
                prepare(LogReq {
                    data: data.as_bytes().to_vec(),
                    ..Default::default()
                })
                .is_err()
            );
        }
    }
}
