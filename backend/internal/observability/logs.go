package observability

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"sync/atomic"
	"time"
)

var logDropped atomic.Uint64
var logQueue chan logEntry
var logEnabled atomic.Bool

type logEntry struct {
	Time       string  `json:"time"`
	Method     string  `json:"method"`
	Route      string  `json:"route"`
	Status     string  `json:"status"`
	DurationMS float64 `json:"duration_ms"`
}

func enqueueLog(k key, seconds float64) {
	if !logEnabled.Load() {
		return
	}
	e := logEntry{time.Now().UTC().Format(time.RFC3339Nano), k.method, k.route, k.status, seconds * 1000}
	select {
	case logQueue <- e:
	default:
		logDropped.Add(1)
	}
}

// Dedicated sanitized request log. Bounded queue and file rotation; disk IO never occurs in request goroutines.
func startLogs(ctx context.Context) {
	path := os.Getenv("ARENA_REQUEST_LOG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		log.Print("6H: request log unavailable")
		return
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		log.Print("6H: request log must be regular file")
		return
	}
	size := info.Size()
	logQueue = make(chan logEntry, 2048)
	logEnabled.Store(true)
	go func() {
		defer func() {
			logEnabled.Store(false)
			if f != nil {
				f.Close()
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-logQueue:
				b, err := json.Marshal(e)
				if err != nil {
					logDropped.Add(1)
					continue
				}
				b = append(b, '\n')
				if size+int64(len(b)) > 20*1024*1024 {
					f.Close()
					if err = os.Rename(path, path+".1"); err != nil {
						logDropped.Add(1)
						log.Print("6H: log rotation failed")
						return
					}
					f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
					if err != nil {
						logDropped.Add(1)
						log.Print("6H: log reopen failed")
						return
					}
					size = 0
				}
				n, err := f.Write(b)
				size += int64(n)
				if err != nil || n != len(b) {
					logDropped.Add(1)
					log.Print("6H: request log write failed")
					return
				}
			}
		}
	}()
}
