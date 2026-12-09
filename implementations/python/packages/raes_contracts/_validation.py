"""Small validation helpers shared by contract models and dataclasses."""

from __future__ import annotations

from collections.abc import Collection, Hashable, Iterable, Sequence
from enum import Enum


def enum_value[EnumT: Enum](enum_type: type[EnumT], raw: object) -> EnumT:
    if isinstance(raw, enum_type):
        return raw
    try:
        return enum_type(str(raw))
    except ValueError as exc:
        # Enum and str() errors carry the rejected value or interpreter text; callers report this message (E7).
        raise ValueError(f"value is not a valid {enum_type.__name__}") from exc


def text_value(raw: object, field_name: str) -> str:
    try:
        return str(raw)
    except ValueError as exc:
        # str() refuses an integer beyond the interpreter digit limit; callers report this message (E7).
        raise ValueError(f"{field_name} cannot be represented as text") from exc


def optional_enum_value[EnumT: Enum](enum_type: type[EnumT], raw: object) -> EnumT | None:
    if raw is None:
        return None
    return enum_value(enum_type, raw)


def require_non_empty_string(value: object, field_name: str) -> None:
    if not isinstance(value, str) or not value:
        raise TypeError(f"{field_name} must be a non-empty string")


def require_string(value: object, field_name: str) -> None:
    if not isinstance(value, str):
        raise TypeError(f"{field_name} must be a string")


def require_optional_string(value: object, field_name: str) -> None:
    if value is not None and not isinstance(value, str):
        raise TypeError(f"{field_name} must be a string or None")


def require_optional_non_empty_string(value: object, field_name: str) -> None:
    if value is not None and (not isinstance(value, str) or not value):
        raise TypeError(f"{field_name} must be a non-empty string or None")


def require_optional_bool(value: object, field_name: str) -> None:
    if value is not None and not isinstance(value, bool):
        raise TypeError(f"{field_name} must be a bool or None")


def require_optional_numeric(value: object, field_name: str) -> None:
    if value is not None and (isinstance(value, bool) or not isinstance(value, (int, float))):
        raise TypeError(f"{field_name} must be numeric or None")


def require_optional_int(value: object, field_name: str) -> None:
    if value is not None and (isinstance(value, bool) or not isinstance(value, int)):
        raise TypeError(f"{field_name} must be an int or None")


def require_non_negative_int(value: object, field_name: str) -> None:
    if isinstance(value, bool) or not isinstance(value, int):
        raise TypeError(f"{field_name} must be an int")
    if value < 0:
        raise ValueError(f"{field_name} must be >= 0")


def require_dict(value: object, field_name: str) -> None:
    if not isinstance(value, dict):
        raise TypeError(f"{field_name} must be a dict")


def require_list(value: object, field_name: str) -> None:
    if not isinstance(value, list):
        raise TypeError(f"{field_name} must be a list")


def require_strings(values: Iterable[object], field_name: str) -> None:
    if any(not isinstance(value, str) for value in values):
        raise TypeError(f"{field_name} must contain only strings")


def _message(message: str, context: dict[str, object]) -> str:
    return message.format(**context) if context else message


def require_distinct[ValuesT: Collection[Hashable]](values: ValuesT, message: str, /, **context: object) -> ValuesT:
    """Return ``values``, or raise ``ValueError(message)`` when an item repeats.

    With context, the message is a ``str.format`` template built only on failure.
    The distinct set is built before the length is read.
    """

    if len(set(values)) != len(values):
        raise ValueError(_message(message, context))
    return values


def require_no_duplicates[ValuesT: Collection[Hashable]](values: ValuesT, label: str) -> ValuesT:
    """Return ``values``, or raise ``"<label> must not contain duplicates"`` when an item repeats."""

    return require_distinct(values, "{label} must not contain duplicates", label=label)


def require_sorted_unique[ValuesT: Sequence[Hashable]](values: ValuesT, message: str, /, **context: object) -> ValuesT:
    """Return ``values``, or raise ``ValueError(message)`` unless they equal their sorted unique tuple."""

    if values != tuple(sorted(set(values))):
        raise ValueError(_message(message, context))
    return values


def require_sorted_and_unique[ValuesT: Sequence[Hashable]](values: ValuesT, label: str) -> ValuesT:
    """Return ``values``, or raise ``"<label> must be sorted and unique"`` unless they are sorted and unique."""

    return require_sorted_unique(values, "{label} must be sorted and unique", label=label)


def require_non_blank(value: str, message: str, /, **context: object) -> str:
    """Return ``value``, or raise ``ValueError(message)`` when it has only whitespace."""

    if not value.strip():
        raise ValueError(_message(message, context))
    return value
