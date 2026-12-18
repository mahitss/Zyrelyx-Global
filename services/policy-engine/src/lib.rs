//! Deterministic contract scoring and a pure JSON transform sandbox.
//!
//! The evaluator does not read the filesystem, open sockets, or call a model.
//! HTTP lives in the binary. This library only transforms values it is given.
#![forbid(unsafe_code)]

mod transform;

pub use transform::{
    evaluate_body, handle_http, CoerceType, DeclarativeOp, MAX_EVAL_BODY, MAX_RULES,
};

use std::collections::BTreeSet;

/// Weights are fixed so the same input always produces the same score.
const COVERAGE_POINTS: u32 = 40;
const DROP_POINTS: u32 = 15;
const COERCION_POINTS: u32 = 10;
const REQUIRED_POINTS: u32 = 8;

/// Inputs to the blast-radius score. Counts are non-negative.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct BlastInput {
    pub fields_touched: u32,
    pub fields_total: u32,
    pub drops: u32,
    pub type_coercions: u32,
    pub required_additions: u32,
}

/// JSON types a rule may name. This is a label, not a parser.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum JsonType {
    String,
    Number,
    Integer,
    Boolean,
    Object,
    Array,
}

/// A structural operation. Applying it to a payload is intentionally absent.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Operation {
    Require { ty: JsonType },
    Redact,
    Coerce { to: JsonType },
    Drop,
}

/// One field rule. `path` is a JSON-pointer-like path such as `/amount_cents`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TransformRule {
    pub path: String,
    pub operation: Operation,
}

/// Why a rule set was rejected.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ValidationError {
    InvalidPath(String),
    DuplicatePath(String),
}

impl std::fmt::Display for ValidationError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            ValidationError::InvalidPath(path) => write!(f, "invalid path: {path}"),
            ValidationError::DuplicatePath(path) => write!(f, "duplicate path: {path}"),
        }
    }
}

impl std::error::Error for ValidationError {}

/// Scores blast radius in the closed range `0..=100`.
///
/// Coverage contributes at most 40 points: `floor(min(touched, total) * 40 / total)`.
/// A zero `fields_total` contributes no coverage. Each drop adds 15, each
/// coercion adds 10, and each required addition adds 8. The sum is clamped.
pub fn blast_radius_score(input: &BlastInput) -> u8 {
    let coverage = if input.fields_total == 0 {
        0
    } else {
        let touched = input.fields_touched.min(input.fields_total);
        touched.saturating_mul(COVERAGE_POINTS) / input.fields_total
    };
    let raw = coverage
        .saturating_add(input.drops.saturating_mul(DROP_POINTS))
        .saturating_add(input.type_coercions.saturating_mul(COERCION_POINTS))
        .saturating_add(input.required_additions.saturating_mul(REQUIRED_POINTS));
    raw.min(100) as u8
}

/// Checks path shape and uniqueness. Does not execute the rules.
pub fn validate_rules(rules: &[TransformRule]) -> Result<(), ValidationError> {
    let mut seen = BTreeSet::new();
    for rule in rules {
        let path = rule.path.trim();
        if !valid_path(path) {
            return Err(ValidationError::InvalidPath(rule.path.clone()));
        }
        if !seen.insert(path.to_string()) {
            return Err(ValidationError::DuplicatePath(path.to_string()));
        }
    }
    Ok(())
}

/// Validates `rules` and scores them against a schema field count.
pub fn score_rules(
    rules: &[TransformRule],
    schema_field_count: u32,
) -> Result<u8, ValidationError> {
    validate_rules(rules)?;
    let mut drops = 0u32;
    let mut type_coercions = 0u32;
    let mut required_additions = 0u32;
    for rule in rules {
        match rule.operation {
            Operation::Drop => drops = drops.saturating_add(1),
            Operation::Coerce { .. } => type_coercions = type_coercions.saturating_add(1),
            Operation::Require { .. } => required_additions = required_additions.saturating_add(1),
            Operation::Redact => {}
        }
    }
    let touched = u32::try_from(rules.len()).unwrap_or(u32::MAX);
    Ok(blast_radius_score(&BlastInput {
        fields_touched: touched,
        fields_total: schema_field_count.max(touched),
        drops,
        type_coercions,
        required_additions,
    }))
}

/// Startup invariant used by the binary before it serves or exits.
pub fn self_check() -> Result<(), String> {
    if blast_radius_score(&BlastInput::default()) != 0 {
        return Err("zero input must score 0".into());
    }
    let saturated = BlastInput {
        fields_touched: u32::MAX,
        fields_total: 1,
        drops: u32::MAX,
        type_coercions: u32::MAX,
        required_additions: u32::MAX,
    };
    if blast_radius_score(&saturated) != 100 {
        return Err("saturated input must score 100".into());
    }
    let rules = [TransformRule {
        path: "/amount_cents".into(),
        operation: Operation::Require {
            ty: JsonType::Integer,
        },
    }];
    score_rules(&rules, 4).map_err(|err| err.to_string())?;
    Ok(())
}

fn valid_path(path: &str) -> bool {
    if path.len() < 2 || !path.starts_with('/') || path.ends_with('/') || path.contains("//") {
        return false;
    }
    path.split('/').skip(1).all(|segment| {
        !segment.is_empty()
            && segment != "."
            && segment != ".."
            && segment.chars().all(|c| !c.is_whitespace())
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn score_is_deterministic_and_bounded() {
        let samples = [
            BlastInput::default(),
            BlastInput {
                fields_touched: 5,
                fields_total: 10,
                drops: 1,
                type_coercions: 1,
                required_additions: 1,
            },
            BlastInput {
                fields_touched: 0,
                fields_total: 0,
                drops: 10,
                type_coercions: 10,
                required_additions: 10,
            },
            BlastInput {
                fields_touched: u32::MAX,
                fields_total: 1,
                drops: u32::MAX,
                type_coercions: u32::MAX,
                required_additions: u32::MAX,
            },
        ];
        for sample in samples {
            let once = blast_radius_score(&sample);
            let twice = blast_radius_score(&sample);
            assert_eq!(once, twice);
            assert!(once <= 100);
        }
    }

    #[test]
    fn known_scores() {
        assert_eq!(blast_radius_score(&BlastInput::default()), 0);
        assert_eq!(
            blast_radius_score(&BlastInput {
                fields_touched: 10,
                fields_total: 10,
                ..BlastInput::default()
            }),
            40
        );
        assert_eq!(
            blast_radius_score(&BlastInput {
                drops: 1,
                ..BlastInput::default()
            }),
            15
        );
        assert_eq!(
            blast_radius_score(&BlastInput {
                drops: 10,
                ..BlastInput::default()
            }),
            100
        );
        assert_eq!(
            blast_radius_score(&BlastInput {
                fields_touched: 5,
                fields_total: 10,
                drops: 1,
                type_coercions: 1,
                required_additions: 1,
            }),
            53
        );
    }

    #[test]
    fn clamps_touched_fields_to_total() {
        let score = blast_radius_score(&BlastInput {
            fields_touched: 100,
            fields_total: 2,
            ..BlastInput::default()
        });
        assert_eq!(score, 40);
    }

    #[test]
    fn rule_structure_and_score() {
        let rules = vec![
            TransformRule {
                path: "/email".into(),
                operation: Operation::Redact,
            },
            TransformRule {
                path: "/note".into(),
                operation: Operation::Drop,
            },
        ];
        assert_eq!(score_rules(&rules, 10).unwrap(), 23);

        let duplicate = vec![
            TransformRule {
                path: "/email".into(),
                operation: Operation::Redact,
            },
            TransformRule {
                path: "/email".into(),
                operation: Operation::Drop,
            },
        ];
        assert!(matches!(
            validate_rules(&duplicate),
            Err(ValidationError::DuplicatePath(_))
        ));
        assert!(validate_rules(&[TransformRule {
            path: "email".into(),
            operation: Operation::Drop
        }])
        .is_err());
        assert!(validate_rules(&[TransformRule {
            path: "/../email".into(),
            operation: Operation::Drop
        }])
        .is_err());
    }

    #[test]
    fn self_check_passes() {
        assert!(self_check().is_ok());
    }
}
