package main

import (
	"context"
	"fmt"
	"time"
)

type BackgroundTask struct {
	name     string
	Interval time.Duration
	Fn       func(context.Context)
}

func (tsk *BackgroundTask) Name() string {
	return tsk.name
}

func NewTask(name string, interval time.Duration, fn func(context.Context)) *BackgroundTask {
	return &BackgroundTask{
		name:     name,
		Interval: interval,
		Fn:       fn,
	}
}

func (tsk *BackgroundTask) Start(ctx context.Context) error {
	if tsk.Interval <= 0 {
		return fmt.Errorf("background task %q requires a positive interval", tsk.name)
	}
	if ctx.Err() != nil {
		return nil
	}
	tsk.Fn(ctx)

	timer := time.NewTimer(tsk.Interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			if ctx.Err() != nil {
				return nil
			}
			timer.Reset(tsk.Interval)
			tsk.Fn(ctx)
		}
	}
}
