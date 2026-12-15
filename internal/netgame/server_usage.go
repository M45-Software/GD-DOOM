package netgame

import (
	"errors"
	"io"
	"log"
)

// UsageLogPrefix identifies player lifecycle records in supervised worker output.
const UsageLogPrefix = "gd-doom-usage "

// SetUsageLog configures connection lifecycle logging before Serve starts.
// Records contain server-generated identifiers and omit names and addresses.
func (s *Server) SetUsageLog(out io.Writer) error {
	if s.started.Load() {
		return errors.New("usage log must be set before Serve")
	}
	if out != nil {
		s.usageLog = log.New(out, UsageLogPrefix, 0)
	}
	return nil
}
