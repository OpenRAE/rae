"""Support package for the repository noxfile (constants, runner, lanes).

Nox runs in the frozen tooling environment, which does not install the RAES
distribution. The ``tools`` package puts the source tree on the import path
(ADR-123), so these modules import the standard-library-only
``raes_contracts.errors``. Nox owns logging for its sessions; these modules do
not configure logging.
"""
