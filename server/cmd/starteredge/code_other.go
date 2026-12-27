//go:build !linux

package main

import (
	"context"
	"errors"
)

func readCode(context.Context, string, string, bool) ([]byte, error) {
	return nil, errors.New("Agent registration requires a supported Linux host")
}
