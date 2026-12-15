package service

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
)

func StartRelayMediaCleanup() {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if err := DeleteExpiredRelayMedia(context.Background()); err != nil {
				common.SysError("temporary relay media cleanup failed: " + err.Error())
			}
		}
	}()
}
