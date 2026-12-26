# Releases

Protolizer follows [Semantic Versioning](https://semver.org). Breaking changes are listed in the changelog and need a new major version, starting with version 1.0.

Releases are made when changes are ready. Security fixes are released as soon as possible.

## Steps

1. Move the entries under "Unreleased" in `CHANGELOG.md` to the new version and date, and merge that change.
2. Tag the commit on `master` and push the tag:

       git tag -s v1.1.0 -m v1.1.0
       git push origin v1.1.0

3. The `release` workflow runs the tests and publishes a source archive, an SBOM and checksums with a signed provenance attestation.

Published versions cannot be changed, because the Go module proxy keeps them. Fix mistakes in a new version, and add a `retract` directive to `go.mod` if needed.

## Verifying a release

    gh attestation verify protolizer-v1.1.0.tar.gz --repo vedadiyan/protolizer
