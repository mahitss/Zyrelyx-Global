//! Declarative JSON transforms. No eval, no I/O.
use std::collections::BTreeMap;

use serde_json::{json, Value};

use crate::{blast_radius_score, BlastInput};

pub const MAX_RULES: usize = 20;
pub const MAX_EVAL_BODY: usize = 256 * 1024;

#[derive(Debug, Clone, PartialEq)]
pub enum CoerceType {
    IntegerCents,
    Integer,
    String,
    Boolean,
}

#[derive(Debug, Clone, PartialEq)]
pub enum DeclarativeOp {
    Rename {
        from: String,
        to: String,
    },
    Coerce {
        path: String,
        target_type: CoerceType,
    },
    Default {
        path: String,
        value: Value,
    },
    Drop {
        path: String,
    },
    ExtractNested {
        from: String,
        to: String,
    },
}

#[derive(Debug)]
pub struct EvalError {
    pub status: u16,
    pub message: String,
}

/// Parses and runs one evaluation request. The body must already be size-capped.
pub fn evaluate_body(body: &[u8]) -> Result<Vec<u8>, EvalError> {
    if body.len() > MAX_EVAL_BODY {
        return Err(EvalError {
            status: 413,
            message: "payload_too_large".into(),
        });
    }
    let request: Value = serde_json::from_slice(body).map_err(|_| EvalError {
        status: 400,
        message: "invalid_json".into(),
    })?;
    let obj = request.as_object().ok_or_else(|| EvalError {
        status: 400,
        message: "body must be an object".into(),
    })?;
    let rules = parse_rules(obj.get("rules"))?;
    let sample = obj
        .get("sample_payload")
        .cloned()
        .ok_or_else(|| EvalError {
            status: 400,
            message: "sample_payload is required".into(),
        })?;
    if !sample.is_object() {
        return Err(EvalError {
            status: 400,
            message: "sample_payload must be an object".into(),
        });
    }
    let schema = obj
        .get("expected_schema")
        .cloned()
        .unwrap_or_else(|| json!({}));
    if !schema.is_object() {
        return Err(EvalError {
            status: 400,
            message: "expected_schema must be an object".into(),
        });
    }
    let total_fields = obj.get("total_fields").and_then(Value::as_u64).unwrap_or(0) as u32;
    let transformed = apply_rules(&rules, sample.clone());
    let schema_errors = schema_errors(&transformed, &schema);
    let adversarial = adversarial_checks(&rules, &sample);
    let adversarial_ok = adversarial
        .iter()
        .all(|check| check["ok"].as_bool() == Some(true));
    let score = score_declarative(&rules, total_fields);
    let valid = schema_errors.is_empty();
    let response = json!({
        "transformed_payload": transformed,
        "valid_against_schema": valid,
        "schema_errors": schema_errors,
        "adversarial_checks": adversarial,
        "blast_radius_score": score,
        "safe_to_stage": valid && adversarial_ok,
    });
    serde_json::to_vec(&response).map_err(|_| EvalError {
        status: 500,
        message: "encode_failed".into(),
    })
}

/// HTTP entry used by the binary for every request.
pub fn handle_http(method: &str, path: &str, body: &[u8]) -> (u16, String) {
    if body.len() > MAX_EVAL_BODY {
        return (413, r#"{"error":"payload_too_large"}"#.into());
    }
    if method == "POST" && path == "/v1/evaluate" {
        return match evaluate_body(body) {
            Ok(bytes) => (200, String::from_utf8_lossy(&bytes).into_owned()),
            Err(err) => (err.status, format!(r#"{{"error":{}}}"#, json!(err.message))),
        };
    }
    if method != "GET" && method != "HEAD" {
        return (405, r#"{"error":"method_not_allowed"}"#.into());
    }
    match path {
        "/healthz" => (200, r#"{"status":"ok"}"#.into()),
        "/readyz" => (200, r#"{"status":"ready"}"#.into()),
        _ => (404, r#"{"error":"not_found"}"#.into()),
    }
}

fn parse_rules(value: Option<&Value>) -> Result<Vec<DeclarativeOp>, EvalError> {
    let Some(value) = value else {
        return Err(EvalError {
            status: 400,
            message: "rules is required".into(),
        });
    };
    let items = value.as_array().ok_or_else(|| EvalError {
        status: 400,
        message: "rules must be an array".into(),
    })?;
    if items.len() > MAX_RULES {
        return Err(EvalError {
            status: 400,
            message: "too many rules".into(),
        });
    }
    let mut rules = Vec::with_capacity(items.len());
    for item in items {
        rules.push(parse_rule(item)?);
    }
    Ok(rules)
}

fn parse_rule(value: &Value) -> Result<DeclarativeOp, EvalError> {
    let obj = value.as_object().ok_or_else(|| EvalError {
        status: 400,
        message: "rule must be an object".into(),
    })?;
    let op = obj.get("op").and_then(Value::as_str).unwrap_or("");
    match op {
        "rename" => Ok(DeclarativeOp::Rename {
            from: required_field(obj, "from")?,
            to: required_field(obj, "to")?,
        }),
        "coerce" => Ok(DeclarativeOp::Coerce {
            path: required_field(obj, "path")?,
            target_type: match obj.get("target_type").and_then(Value::as_str).unwrap_or("") {
                "integer_cents" => CoerceType::IntegerCents,
                "integer" => CoerceType::Integer,
                "string" => CoerceType::String,
                "boolean" => CoerceType::Boolean,
                _ => {
                    return Err(EvalError {
                        status: 400,
                        message: "invalid coerce target_type".into(),
                    })
                }
            },
        }),
        "default" => {
            let path = required_field(obj, "path")?;
            let value = obj.get("value").cloned().ok_or_else(|| EvalError {
                status: 400,
                message: "default value is required".into(),
            })?;
            Ok(DeclarativeOp::Default { path, value })
        }
        "drop" => Ok(DeclarativeOp::Drop {
            path: required_field(obj, "path")?,
        }),
        "extract_nested" => Ok(DeclarativeOp::ExtractNested {
            from: required_field(obj, "from")?,
            to: required_field(obj, "to")?,
        }),
        _ => Err(EvalError {
            status: 400,
            message: format!("unknown op {op}"),
        }),
    }
}

fn required_field(obj: &serde_json::Map<String, Value>, key: &str) -> Result<String, EvalError> {
    match obj.get(key).and_then(Value::as_str) {
        Some(value) if !value.is_empty() => Ok(value.to_string()),
        _ => Err(EvalError {
            status: 400,
            message: format!("{key} is required"),
        }),
    }
}

fn apply_rules(rules: &[DeclarativeOp], mut payload: Value) -> Value {
    for rule in rules {
        payload = apply_one(rule, payload);
    }
    payload
}

fn apply_one(rule: &DeclarativeOp, mut payload: Value) -> Value {
    match rule {
        DeclarativeOp::Rename { from, to } => {
            if let Some(obj) = payload.as_object_mut() {
                if let Some(value) = obj.remove(from) {
                    obj.insert(to.clone(), value);
                }
            }
        }
        DeclarativeOp::Coerce { path, target_type } => {
            if let Some(current) = get_path(&payload, path).cloned() {
                if let Some(coerced) = coerce(&current, target_type) {
                    let _ = set_path(&mut payload, path, coerced);
                }
            }
        }
        DeclarativeOp::Default { path, value } => {
            let missing = match get_path(&payload, path) {
                None => true,
                Some(Value::Null) => true,
                Some(_) => false,
            };
            if missing {
                let _ = set_path(&mut payload, path, value.clone());
            }
        }
        DeclarativeOp::Drop { path } => {
            let _ = remove_path(&mut payload, path);
        }
        DeclarativeOp::ExtractNested { from, to } => {
            if let Some(value) = get_path(&payload, from).cloned() {
                if let Some(obj) = payload.as_object_mut() {
                    obj.insert(to.clone(), value);
                }
            }
        }
    }
    payload
}

fn coerce(value: &Value, target: &CoerceType) -> Option<Value> {
    match target {
        CoerceType::Integer => coerce_integer(value).map(|n| json!(n)),
        CoerceType::IntegerCents => coerce_cents(value).map(|n| json!(n)),
        CoerceType::String => Some(Value::String(coerce_string(value))),
        CoerceType::Boolean => coerce_bool(value).map(|b| Value::Bool(b)),
    }
}

fn coerce_integer(value: &Value) -> Option<i64> {
    match value {
        Value::Number(n) => n.as_i64(),
        Value::String(s) => {
            let s = s.trim();
            if s.is_empty() || s.contains('.') {
                return None;
            }
            s.parse().ok()
        }
        _ => None,
    }
}

fn coerce_cents(value: &Value) -> Option<i64> {
    match value {
        Value::String(s) => parse_decimal_cents(s),
        Value::Number(n) => {
            if n.as_i64().is_some() && !format!("{n}").contains('.') {
                n.as_i64()
            } else {
                n.as_f64().map(|f| (f * 100.0).round() as i64)
            }
        }
        _ => None,
    }
}

fn parse_decimal_cents(raw: &str) -> Option<i64> {
    let raw = raw.trim();
    if raw.is_empty() {
        return None;
    }
    let neg = raw.starts_with('-');
    let raw = raw.trim_start_matches('-');
    let (whole, frac) = match raw.split_once('.') {
        Some((whole, frac)) => (whole, frac),
        None => return raw.parse::<i64>().ok().map(|n| if neg { -n } else { n }),
    };
    if whole.is_empty()
        || !whole.bytes().all(|b| b.is_ascii_digit())
        || !frac.bytes().all(|b| b.is_ascii_digit())
    {
        return None;
    }
    let dollars: i64 = whole.parse().ok()?;
    let mut digits = frac.to_string();
    if digits.len() < 2 {
        while digits.len() < 2 {
            digits.push('0');
        }
    }
    let mut cents: i64 = digits[..2].parse().ok()?;
    if digits.len() > 2 && digits.as_bytes()[2] >= b'5' {
        cents += 1;
    }
    let total = dollars.saturating_mul(100).saturating_add(cents);
    Some(if neg { -total } else { total })
}

fn coerce_string(value: &Value) -> String {
    match value {
        Value::String(s) => s.clone(),
        Value::Number(n) => n.to_string(),
        Value::Bool(b) => b.to_string(),
        Value::Null => String::new(),
        other => other.to_string(),
    }
}

fn coerce_bool(value: &Value) -> Option<bool> {
    match value {
        Value::Bool(b) => Some(*b),
        Value::Number(n) => n.as_i64().and_then(|n| match n {
            0 => Some(false),
            1 => Some(true),
            _ => None,
        }),
        Value::String(s) => match s.trim().to_ascii_lowercase().as_str() {
            "true" | "1" => Some(true),
            "false" | "0" => Some(false),
            _ => None,
        },
        _ => None,
    }
}

fn get_path<'a>(value: &'a Value, path: &str) -> Option<&'a Value> {
    let mut cur = value;
    for segment in path.split('.') {
        if segment.is_empty() {
            return None;
        }
        cur = cur.as_object()?.get(segment)?;
    }
    Some(cur)
}

fn set_path(value: &mut Value, path: &str, next: Value) -> bool {
    let segments: Vec<&str> = path.split('.').filter(|s| !s.is_empty()).collect();
    if segments.is_empty() {
        return false;
    }
    if !value.is_object() {
        *value = json!({});
    }
    let mut cur = value;
    for segment in &segments[..segments.len() - 1] {
        let Some(obj) = cur.as_object_mut() else {
            return false;
        };
        if !obj.get(*segment).is_some_and(Value::is_object) {
            obj.insert((*segment).to_string(), json!({}));
        }
        let Some(child) = obj.get_mut(*segment) else {
            return false;
        };
        cur = child;
    }
    let Some(obj) = cur.as_object_mut() else {
        return false;
    };
    obj.insert(segments[segments.len() - 1].to_string(), next);
    true
}

fn remove_path(value: &mut Value, path: &str) -> bool {
    let segments: Vec<&str> = path.split('.').filter(|s| !s.is_empty()).collect();
    if segments.is_empty() {
        return false;
    }
    let mut cur = value;
    for segment in &segments[..segments.len() - 1] {
        let Some(obj) = cur.as_object_mut() else {
            return false;
        };
        let Some(child) = obj.get_mut(*segment) else {
            return false;
        };
        cur = child;
    }
    let Some(obj) = cur.as_object_mut() else {
        return false;
    };
    obj.remove(segments[segments.len() - 1]).is_some()
}

fn schema_fields(schema: &Value) -> (Vec<String>, BTreeMap<String, String>) {
    let mut required = Vec::new();
    let mut types = BTreeMap::new();
    let Some(obj) = schema.as_object() else {
        return (required, types);
    };
    if let Some(typed) = obj.get("types").and_then(Value::as_object) {
        for (key, value) in typed {
            if let Some(kind) = value.as_str() {
                types.insert(key.clone(), kind.to_string());
            }
        }
        if let Some(list) = obj.get("required").and_then(Value::as_array) {
            for item in list {
                if let Some(key) = item.as_str() {
                    required.push(key.to_string());
                }
            }
        } else {
            required.extend(types.keys().cloned());
        }
        return (required, types);
    }
    for (key, value) in obj {
        if key == "required" || key == "types" {
            continue;
        }
        if let Some(kind) = value.as_str() {
            types.insert(key.clone(), kind.to_string());
            required.push(key.clone());
        }
    }
    (required, types)
}

fn schema_errors(payload: &Value, schema: &Value) -> Vec<String> {
    let (required, types) = schema_fields(schema);
    let mut errors = Vec::new();
    let obj = payload.as_object();
    for key in &required {
        match obj.and_then(|o| o.get(key)) {
            None | Some(Value::Null) => errors.push(format!("missing {key}")),
            Some(value) => {
                if let Some(expected) = types.get(key) {
                    if !type_matches(value, expected) {
                        errors.push(format!("{key}: expected {expected}"));
                    }
                }
            }
        }
    }
    errors
}

fn type_matches(value: &Value, expected: &str) -> bool {
    match expected {
        "string" => value.is_string(),
        "integer" => value.as_i64().is_some() && !value.as_f64().is_some_and(|f| f.fract() != 0.0),
        "number" => value.is_number(),
        "boolean" => value.is_boolean(),
        "object" => value.is_object(),
        "array" => value.is_array(),
        _ => false,
    }
}

fn adversarial_checks(rules: &[DeclarativeOp], sample: &Value) -> Vec<Value> {
    let cases = [
        ("null_field", null_fields(sample)),
        ("missing_key", drop_first_key(sample)),
        ("empty_object", json!({})),
        ("unicode_value", unicode_payload(sample)),
    ];
    cases
        .into_iter()
        .map(|(name, payload)| {
            let ran = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
                apply_rules(rules, payload)
            }));
            match ran {
                Ok(_) => json!({"name": name, "ok": true}),
                Err(_) => json!({"name": name, "ok": false, "error": "panic"}),
            }
        })
        .collect()
}

fn null_fields(sample: &Value) -> Value {
    let mut out = sample.clone();
    if let Some(obj) = out.as_object_mut() {
        let keys: Vec<String> = obj.keys().cloned().collect();
        for key in keys {
            obj.insert(key, Value::Null);
        }
    }
    out
}

fn drop_first_key(sample: &Value) -> Value {
    let mut out = sample.clone();
    if let Some(obj) = out.as_object_mut() {
        if let Some(key) = obj.keys().next().cloned() {
            obj.remove(&key);
        }
    }
    out
}

fn unicode_payload(sample: &Value) -> Value {
    let mut out = sample.clone();
    if let Some(obj) = out.as_object_mut() {
        if let Some((key, _)) = obj.iter().next().map(|(k, v)| (k.clone(), v.clone())) {
            obj.insert(key, Value::String("héllo 你好".into()));
        } else {
            obj.insert("_probe".into(), Value::String("héllo 你好".into()));
        }
    }
    out
}

fn score_declarative(rules: &[DeclarativeOp], total_fields: u32) -> u8 {
    let mut drops = 0u32;
    let mut coercions = 0u32;
    let mut additions = 0u32;
    for rule in rules {
        match rule {
            DeclarativeOp::Drop { .. } => drops = drops.saturating_add(1),
            DeclarativeOp::Coerce { .. } => coercions = coercions.saturating_add(1),
            DeclarativeOp::Default { .. } => additions = additions.saturating_add(1),
            DeclarativeOp::Rename { .. } | DeclarativeOp::ExtractNested { .. } => {}
        }
    }
    let touched = u32::try_from(rules.len()).unwrap_or(u32::MAX);
    let total = if total_fields == 0 {
        touched
    } else {
        total_fields.max(touched)
    };
    blast_radius_score(&BlastInput {
        fields_touched: touched,
        fields_total: total,
        drops,
        type_coercions: coercions,
        required_additions: additions,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn applies_all_five_ops() {
        let body = br#"{
            "rules": [
                {"op":"rename","from":"buyer_email","to":"customer_email"},
                {"op":"coerce","path":"amount_cents","target_type":"integer_cents"},
                {"op":"coerce","path":"quantity","target_type":"integer"},
                {"op":"default","path":"currency","value":"USD"},
                {"op":"drop","path":"legacy_unused_field"},
                {"op":"extract_nested","from":"customer.email","to":"alt_email"}
            ],
            "sample_payload": {
                "buyer_email":"ada@example.com",
                "amount_cents":"129.50",
                "quantity":"42",
                "legacy_unused_field": true,
                "customer": {"email":"ada@example.com"}
            },
            "expected_schema": {
                "customer_email":"string",
                "amount_cents":"integer",
                "quantity":"integer",
                "currency":"string",
                "alt_email":"string"
            },
            "total_fields": 5
        }"#;
        let (status, raw) = handle_http("POST", "/v1/evaluate", body);
        assert_eq!(status, 200, "{raw}");
        let parsed: Value = serde_json::from_str(&raw).unwrap();
        let out = &parsed["transformed_payload"];
        assert_eq!(out["customer_email"], "ada@example.com");
        assert_eq!(out["amount_cents"], 12950);
        assert_eq!(out["quantity"], 42);
        assert_eq!(out["currency"], "USD");
        assert_eq!(out["alt_email"], "ada@example.com");
        assert!(out.get("legacy_unused_field").is_none());
        assert!(out.get("buyer_email").is_none());
        assert_eq!(parsed["valid_against_schema"], true);
        let score = parsed["blast_radius_score"].as_u64().unwrap();
        assert!(score <= 100);
        assert_eq!(parsed["safe_to_stage"], true);
        for check in parsed["adversarial_checks"].as_array().unwrap() {
            assert_eq!(check["ok"], true, "{check}");
        }
    }

    #[test]
    fn schema_failure_and_unknown_op() {
        let bad_schema = br#"{
            "rules": [{"op":"default","path":"currency","value":"USD"}],
            "sample_payload": {},
            "expected_schema": {"customer_email":"string"},
            "total_fields": 1
        }"#;
        let (status, raw) = handle_http("POST", "/v1/evaluate", bad_schema);
        assert_eq!(status, 200);
        let parsed: Value = serde_json::from_str(&raw).unwrap();
        assert_eq!(parsed["valid_against_schema"], false);
        assert!(parsed["schema_errors"]
            .as_array()
            .unwrap()
            .iter()
            .any(|e| e.as_str().unwrap().contains("customer_email")));
        assert_eq!(parsed["safe_to_stage"], false);

        let unknown = br#"{"rules":[{"op":"eval","path":"x"}],"sample_payload":{},"expected_schema":{},"total_fields":1}"#;
        let (status, raw) = handle_http("POST", "/v1/evaluate", unknown);
        assert_eq!(status, 400, "{raw}");
    }

    #[test]
    fn blast_radius_stays_in_range_and_body_limit() {
        let mut rules = Vec::new();
        for i in 0..10 {
            rules.push(json!({"op":"drop","path": format!("f{i}")}));
        }
        let body = json!({
            "rules": rules,
            "sample_payload": {"f0": 1},
            "expected_schema": {},
            "total_fields": 1
        });
        let raw = serde_json::to_vec(&body).unwrap();
        let (status, response) = handle_http("POST", "/v1/evaluate", &raw);
        assert_eq!(status, 200);
        let parsed: Value = serde_json::from_str(&response).unwrap();
        let score = parsed["blast_radius_score"].as_u64().unwrap();
        assert!(score <= 100);
        assert_eq!(score, 100);

        let huge = vec![b' '; MAX_EVAL_BODY + 1];
        let (status, _) = handle_http("POST", "/v1/evaluate", &huge);
        assert_eq!(status, 413);
    }

    #[test]
    fn health_routes_still_answer() {
        assert_eq!(handle_http("GET", "/healthz", b"").0, 200);
        assert_eq!(handle_http("POST", "/healthz", b"").0, 405);
    }
}
