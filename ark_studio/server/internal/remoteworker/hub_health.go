// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"time"

	"arkstudio/go/internal/wsock"
)

const (
	defaultWorkerPingInterval = 20 * time.Second
	defaultWorkerReadTimeout  = 65 * time.Second
)

func (h *Hub) readTimeout() time.Duration {
	if h.ReadTimeout > 0 {
		return h.ReadTimeout
	}
	return defaultWorkerReadTimeout
}

func (h *Hub) pingInterval() time.Duration {
	if h.PingInterval > 0 {
		return h.PingInterval
	}
	if h.ReadTimeout > 0 && h.ReadTimeout/3 < defaultWorkerPingInterval {
		d := h.ReadTimeout / 3
		if d < 10*time.Millisecond {
			d = 10 * time.Millisecond
		}
		return d
	}
	return defaultWorkerPingInterval
}

func (h *Hub) configureConnWatchdog(conn *wsock.Conn) {
	conn.SetReadTimeout(h.readTimeout())
	conn.SetPongHandler(func() {
		conn.TouchReadDeadline()
	})
}

func (h *Hub) sendWelcome(w *workerState, conn *wsock.Conn, reqID, workerID, mirrorDir, safeOwner string) error {
	welcomeBytes, err := encodeEnvelope(MsgWelcome, reqID, WelcomePayload{
		WorkerID:  workerID,
		MirrorDir: mirrorDir,
		Owner:     safeOwner,
	})
	if err != nil {
		h.detachWorker(w, conn)
		return err
	}
	if err := conn.WriteMessage(wsock.OpText, welcomeBytes); err != nil {
		h.detachWorker(w, conn)
		return err
	}
	return nil
}
