package service

import (
	"context"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var logStatusBackfillOnce sync.Once

func StartLogStatusBackfillWorker() {
	logStatusBackfillOnce.Do(func() {
		if !common.IsMasterNode || common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
			return
		}
		go func() {
			owner := common.NewRequestId()
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for now := range ticker.C {
				acquired, err := model.AcquireSystemTaskLock("log_status_backfill", "log-status-backfill", owner, now.Add(15*time.Second).Unix())
				if err != nil {
					common.SysError("log status backfill lease: " + err.Error())
					continue
				}
				if !acquired {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				err = model.ReconcileLogStatusCodes(ctx, 500)
				cancel()
				if err != nil {
					common.SysError("log status backfill: " + err.Error())
				}
				if err := model.ReleaseSystemTaskLock("log-status-backfill", owner); err != nil {
					common.SysError("log status backfill release: " + err.Error())
				}
			}
		}()
	})
}
