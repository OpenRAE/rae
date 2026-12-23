"""Repo policy enforcement helpers for RAES SDL.

The frozen tooling environment does not install the RAES distribution. The
``tools`` package puts the source tree on the import path (ADR-123), so these
modules import the standard-library-only ``raes_contracts.errors`` and
``raes_contracts.operational_logging`` from that tree.
"""
