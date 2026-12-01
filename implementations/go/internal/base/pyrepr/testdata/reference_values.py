"""Record the reference conversions of JSON values.

Run from the repository root:
implementations/python/.venv/bin/python -I implementations/go/internal/base/pyrepr/testdata/reference_values.py

Each vector holds JSON text and the reference str(), repr(), bool(), int()
and iteration results. A failed int() or iteration records null. Object
members appear in sorted key order. The script reads no expected Go output.
"""

import json
from pathlib import Path

OUTPUT = Path(__file__).with_name("value-vectors.json")
TEXTS = [
    "null",
    "true",
    "false",
    "0",
    "-0",
    "1",
    "-17",
    "123456789012345678901234567890",
    "-123456789012345678901234567890",
    "0.0",
    "-0.0",
    "1.0",
    "1.5",
    "-2.5",
    "0.1",
    "1e2",
    "1E2",
    "1e-2",
    "1e-5",
    "0.0001",
    "0.00001",
    "123456789.125",
    "1e15",
    "1e16",
    "1.5e16",
    "12345678901234567.0",
    "1e300",
    "1e400",
    "-1e400",
    "2.5e-300",
    "5e-324",
    '""',
    '"a"',
    '" 12 "',
    '"+12"',
    '"-12"',
    '"1_000"',
    '"_1"',
    '"1_"',
    '"1__0"',
    '"+-1"',
    '"-_1"',
    '"0x10"',
    '"1.5"',
    '"abc"',
    '"\\u0661\\u0662"',
    '"\\u00e9t\\u00e9"',
    '"it\'s"',
    '"say \\"hi\\""',
    '"tab\\tnew\\nline"',
    '"\\u2028"',
    '"\\u00a0 5 "',
    '"\\u001c5"',
    '"\\u00855\\u2003"',
    '"\\u000b7\\u000c"',
    '"\\u0663_\\u0664"',
    '"1 2"',
    '"--1"',
    '"+"',
    '"-"',
    '" "',
    '"0_0"',
    '"007"',
    '"\\ud835\\udfd7"',
    '"\\uff11\\uff12"',
    '"\\u00b2"',
    '"\\u2167"',
    "[]",
    "[1, 2]",
    '["a", null, true]',
    "[[1], {}]",
    "{}",
    '{"a": 1}',
    '{"a": [1, 2], "b": {"c": null}}',
]


def attempt(function, value):
    try:
        return function(value)
    except (TypeError, ValueError, OverflowError):
        return None


def items(value):
    if isinstance(value, (str, list, dict)):
        return [item for item in value]
    return None


def main():
    vectors = []
    for text in TEXTS:
        value = json.loads(text)
        result = attempt(int, value)
        vectors.append(
            {
                "json": text,
                "str": str(value),
                "repr": repr(value),
                "truthy": bool(value),
                "int": None if result is None else str(result),
                "items": items(value),
            }
        )
    OUTPUT.write_text(
        json.dumps(vectors, indent=1, ensure_ascii=False) + "\n", encoding="utf-8"
    )
    print(f"recorded {len(vectors)} vectors")


if __name__ == "__main__":
    main()
