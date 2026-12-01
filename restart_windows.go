package gockup

import "errors"

// Windows has no exec that keeps the process and its stdio, so gockup only warns.
const canRestart = false

func execSelf(string, []string) error { return errors.ErrUnsupported }
