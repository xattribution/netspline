//go:build !darwin

package drive

import "context"

func takeAway(context.Context, string) {}
