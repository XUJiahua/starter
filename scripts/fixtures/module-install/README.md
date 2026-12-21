# Installation structure fixture

`source/` contains the five supported wiring files copied byte for byte from
foundation commit `1851ff7e583783a0aaedb58605e2e07c6d4683ac`. The structural
test checks each SHA256 against `module-install.py`'s `SUPPORTED_WIRING` before
using it in its disposable Git repository. `web/src/starter/modules/index.js`
is refreshed whenever the built-in module declarations change (UI phases 1 and 3–6); the test also
checks the pinned hashes against this repository's real wiring files. This keeps the test independent of
handwritten module evolution in the downstream application running the tests.

The two configuration wiring files were refreshed byte for byte from
`3ffd4a39408ebff861f399da85bdd6c4f40f79ec` for the bounded gateway-admission
configuration. Their pins remain fixed; unknown wiring is still refused.

These files are never compiled, executed as SQL, or read by the installation
tool itself. They are not a compatibility path or an installation fallback.
The real tool still refuses public wiring that differs from the supported
hashes. Its synthetic structural report is not live28+14 policy evidence.
