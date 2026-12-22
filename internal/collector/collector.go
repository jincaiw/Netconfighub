package collector

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/netconfighub/netconfighub/internal/apperr"
	"github.com/netconfighub/netconfighub/internal/model"
)

type UnifiedCollector struct {
	sshClient    *SSHCollector
	telnetClient *TelnetCollector
}

func NewCollector() *UnifiedCollector {
	return &UnifiedCollector{
		sshClient:    NewSSHCollector(10 * time.Second),
		telnetClient: NewTelnetCollector(10 * time.Second),
	}
}

func (c *UnifiedCollector) Collect(device *model.Device) (string, error) {
	return c.CollectContext(context.Background(), device)
}

func (c *UnifiedCollector) CollectContext(ctx context.Context, device *model.Device) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	switch device.Protocol {
	case model.ConnProtocolSSH:
		return c.sshClient.CollectContext(ctx, *device)
	case model.ConnProtocolTelnet:
		return c.telnetClient.CollectContext(ctx, *device)
	default:
		return "", fmt.Errorf("不支持的连接协议: %s", device.Protocol)
	}
}

func connectionErrorKind(err error) error {
	var op net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &op) && op.Timeout() {
		return apperr.ErrConnectTimeout
	}
	return apperr.ErrConnectFailed
}
