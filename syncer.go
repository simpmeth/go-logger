package go_logger

import "net"

type WriteSyncer struct {
	conn net.Conn
	nr   *needRebuild
}

func (z *WriteSyncer) Close() error {
	return z.conn.Close()
}

func (z *WriteSyncer) Write(p []byte) (int, error) {
	n, err := z.conn.Write(p)
	if err != nil {
		z.nr.mu.Lock()
		z.nr.need = true
		z.nr.mu.Unlock()
		_, _ = z.conn.Write(p)
		return 0, err
	}
	return n, nil
}

func (z *WriteSyncer) Sync() error {
	return nil
}
