// Package faker provides a simple interface for generating fake data for testing.
package faker

import (
	"math/rand/v2"
	"time"
)

var letters = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")

type Faker struct{}

func NewFaker() *Faker {
	return &Faker{}
}

func (f *Faker) Time() time.Time {
	return time.Now().Add(time.Duration(f.Num(1, 100)) * time.Hour)
}

func (f *Faker) Str(length int) string {
	b := make([]rune, max(0, length))
	for i := range b {
		b[i] = letters[rand.IntN(len(letters))]
	}
	return string(b)
}

func (f *Faker) Path() string {
	return "/" + f.Str(10) + "/" + f.Str(10) + "/" + f.Str(10)
}

func (f *Faker) Email() string {
	return f.Str(10) + "@example.com"
}

func (f *Faker) Bool() bool {
	return rand.IntN(2) == 1
}

// Num returns a random integer between the two endpoints, inclusive.
func (f *Faker) Num(min, max int) int {
	if min > max {
		min, max = max, min
	}
	span := uint64(max) - uint64(min) + 1
	if span == 0 {
		return int(rand.Uint64())
	}
	return int(uint64(min) + rand.Uint64N(span))
}
