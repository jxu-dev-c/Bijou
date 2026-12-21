//go:build !windows

package app

import "errors"

func cliOnPath(string) bool { return false }

func addCLIToPath(string) error { return errors.ErrUnsupported }
