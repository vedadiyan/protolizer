# Architecture

| Package | Responsibility |
|---|---|
| `protolizer` | The shared codecs, and export and import of type descriptions |
| `codecs` | `Dynamic` for structs, `Static` for generated code, and `Typeless` for maps |
| `metadata` | Descriptions of message types, created from struct tags, and their registry |
| `pdk` | Encoding and decoding of single values. It is the only place with the wire format, and all codecs and generated code use it |
| `util` | Helpers for reflection |
| `benchmarks` | Benchmarks of the codecs and of Google's library |

## Registration

`metadata` reads the struct tags of a type once and stores the description under its name and its Go type. The registry is replaced as a whole, so it is read without a lock.

`Dynamic.Register` creates an encoder and a decoder for every field in advance. `Typeless` does the same for a description. If it does not come from a Go type, a nested message is searched by its name when it is needed first.

## Encoding

The dynamic and typeless codecs append to a pooled slice, and return a copy of the used part. The static codec calls the generated `Encode` method for each field that is not zero. Fields are written in the order of their numbers.

## Decoding

The previous content of a message is removed, but the memory of its lists is used again. Static messages then get the values set by `Init`.

Before a list is decoded, its items are counted, so that memory is allocated once. The count cannot be larger than the input. Unknown fields, and fields with another wire type, are skipped.

Fields of type `bytes` point to the input. Everything else is copied.
