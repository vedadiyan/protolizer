package codecs

import "errors"

// maxDepth is the number of messages that can be nested in each other. It keeps
// malicious input and cyclic values from exhausting the stack.
const maxDepth = 10000

// errTooDeep is returned if messages are nested deeper than maxDepth.
var errTooDeep = errors.New("messages are nested too deeply")
