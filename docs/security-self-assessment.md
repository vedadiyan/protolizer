# Security self-assessment

Written by the project. It is not an independent audit.

## Metadata

| | |
|---|---|
| Software | https://github.com/vedadiyan/protolizer |
| Language | Go |
| Security provider | No. Protolizer is a library for encoding data |
| Dependencies | `go.mod`. An SBOM is attached to each release |

## Overview

Protolizer encodes and decodes protobuf messages. It runs inside the process of the application, with the same permissions.

### Actors

- **The application** defines the message types and is trusted.
- **Messages** can come from outside and are not trusted.

### Goals

- Invalid messages lead to an error, not to a panic.
- The memory used for a message is limited by its size and its type.

### Non-goals

- Encryption and signatures.
- Validation of values, including whether strings are valid UTF-8.
- Limiting the size of messages. The application does this before decoding.

## Security functions

- Lengths are checked before memory is allocated.
- The nesting of messages and groups is limited: to 10,000 levels in the dynamic codec and for groups, and to 20,000 in the static codec.
- The decoders were fuzzed and compared with the official library for version 1.1.0.

## Known risks

- Decoded `bytes` fields share the memory of the input.
- Items of a list take more memory than their encoded form, up to the size of the Go type for each two bytes.
- The library is not widely used and has not been audited.

## Development practices

Pull requests are tested with the race detector, vetted, and scanned with `govulncheck` and CodeQL. Dependabot proposes updates. CI actions are pinned to commits. Releases have a signed provenance attestation.

## Security issues

See [SECURITY.md](../SECURITY.md).
