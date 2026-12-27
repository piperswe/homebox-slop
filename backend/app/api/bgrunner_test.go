package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBackgroundTaskRetainsName(t *testing.T) {
	task := NewTask("scheduled-test", time.Minute, func(context.Context) {})
	require.Equal(t, "scheduled-test", task.Name())
}
