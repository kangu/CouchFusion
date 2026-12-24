//go:build !darwin && !linux

package app

import (
	"context"
	"errors"
)

func runRepairCommand(context.Context, []string, string, func(string)) ([]byte, error) {
	return nil, errors.New("unsupported installer platform")
}
