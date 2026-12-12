package tracekitx

import "errors"

// ErrInvalidConfig marks configuration validation failures from Init,
// InitFromEnv and New. It is wrapped (not returned bare), so callers can use
// errors.Is to distinguish bad configuration from I/O or sink failures.
//
//	if _, err := tracekitx.InitFromEnv("APP", "app"); errors.Is(err, tracekitx.ErrInvalidConfig) {
//	    // fix APP_TRACE_LEVEL / APP_TRACE_CAPACITY / ...
//	}
var ErrInvalidConfig = errors.New("tracekitx: invalid config")
