# Changelog

## Unreleased

### Added

- The typeless codec supports nested messages, also in lists and maps, and recursive types.
- `Type.MessageOf` returns the description of the message in a field.

### Fixed

- The typeless codec keeps fields that are set to their zero value if the Go type of the field is a pointer. Before, an empty `optional` field was lost.
- The typeless codec cuts integers to the size of the field when it decodes them, like the other codecs, and returns an error if an integer does not fit when it encodes. Before, it wrote a wrong value.

## 1.1.0 - 2026-12-27

### Added

- More tests, examples, CI and project documents.

### Fixed

- The static codec returns an error for messages that are nested too deeply. Before, such a message could exhaust the stack and end the program.
- The README described functions that do not exist.

## 1.0.0 - 2026-12-27

### Changed

- **Breaking:** `int32`, `int64` and some maps are encoded like in other protobuf libraries. Earlier versions cannot exchange these values with this one. The tags `zigzag32` and `zigzag64` stand for `sint32` and `sint64`.
- **Breaking:** decoding replaces the previous content of a message instead of adding to it.
- Encoding and decoding are faster and allocate less.

### Added

- Documentation comments.

### Fixed

- Unknown fields are skipped, and lists of numbers that are not packed are accepted.
- Map entries can be split, in any order, or without a key or a value. Maps of messages and of fixed-size numbers work.
- Recursive types, lists of bytes, nil messages and types with the same name in different packages work.
- Broken items in a list are reported.
- Decoding maps and registering types at the same time in several goroutines is safe.
- `ExportType` and `ExportModule` work, also for recursive types.
- Empty lists and maps no longer produce invalid messages.
- The static codec no longer returns bytes from a buffer that is used again.
