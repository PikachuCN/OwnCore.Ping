package main

import (
	"context"
	"log"
	"time"

	"owncore.ping/internal/protocol"
)

func (r *agentRunner) handleUninstall(ctx context.Context, sess *wsSession, reqID string, cmd protocol.UninstallCmd) {
	if cmd.CommandID == "" {
		cmd.CommandID = reqID
	}

	var ack protocol.UninstallAck
	var cleanupFn func()
	if r.uninstallFn != nil {
		ack, cleanupFn = r.uninstallFn(cmd)
	} else {
		ack, cleanupFn = preparePlatformUninstall(cmd)
	}

	if ack.CommandID == "" {
		ack.CommandID = cmd.CommandID
	}
	if ack.NodeID == "" {
		ack.NodeID = r.getNodeID()
	}

	env, err := protocol.NewEnvelope(protocol.MsgUninstallAck, reqID, ack)
	if err != nil {
		log.Printf("marshal uninstall_ack failed: %v", err)
		return
	}
	if err := sess.send(ctx, env); err != nil {
		log.Printf("send uninstall_ack failed: %v", err)
		return
	}

	if !ack.Accepted {
		log.Printf("remote uninstall declined (type=%s): %s", ack.InstallType, ack.Error)
		return
	}

	r.uninstallOnce.Do(func() {
		log.Printf("remote uninstall accepted (type=%s, keepData=%v); scheduling clean shutdown", ack.InstallType, cmd.KeepData)
		r.setPostStopUninstall(cleanupFn)
		go func() {
			// Give WebSocket writer enough time to flush UninstallAck before shutting down.
			time.Sleep(350 * time.Millisecond)
			r.requestStop()
		}()
	})
}

func (r *agentRunner) setPostStopUninstall(fn func()) {
	r.postStopMu.Lock()
	r.uninstalling = true
	r.postStopUninstall = fn
	r.postStopMu.Unlock()
}

func (r *agentRunner) isUninstalling() bool {
	r.postStopMu.Lock()
	defer r.postStopMu.Unlock()
	return r.uninstalling
}

// RunPostStopUninstall executes any scheduled platform uninstall cleanup after
// runner.Run has exited and runner.Close has released all open file handles.
func (r *agentRunner) RunPostStopUninstall() {
	r.postStopMu.Lock()
	fn := r.postStopUninstall
	r.postStopUninstall = nil
	r.postStopMu.Unlock()
	if fn != nil {
		fn()
	}
}
