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

func TestBackgroundTaskRejectsInvalidIntervalAndCanceledStart(t *testing.T) {
	called := false
	task := NewTask("fixture", 0, func(context.Context) { called = true })
	require.Error(t, task.Start(t.Context()))
	require.False(t, called)

	task.Interval = time.Second
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, task.Start(ctx))
	require.False(t, called)
}
