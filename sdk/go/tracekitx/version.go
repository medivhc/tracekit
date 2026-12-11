package tracekitx

import "medivhc/tracekit"

// Version is the module version of the tracekit SDK. It mirrors
// tracekit.Version so services can report one value for the library and its Go
// embed layer. It is independent of the event schema version (Event.Version).
const Version = tracekit.Version
