# Installation structure fixture

[The installer](../../module-install.py) pins five integration files in `SUPPORTED_WIRING`.
The copies under [source](source) cover the Go module registry, server configuration,
production command configuration, Vue module declarations and PostgreSQL runtime grants.

[The structural tests](../../module-install.test.py) check each fixture digest before copying
it into a disposable Git repository. They also check the pins against the live foundation
or, in a downstream application, the locked foundation commit. Update the corresponding
copy and digest together when a reviewed foundation change affects one of these files.

The installer reads the target checkout. It never falls back to this directory.
The synthetic report exercises plan, patch, doctor and rejection paths. Real candidates
still need [independent verification](../../../docs/starter/generator.md) covering
28 CRUD, 14 role and 12 query assertions.
