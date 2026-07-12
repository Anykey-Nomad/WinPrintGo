//go:build !windows

// Package winprint provides a standalone Windows GDI printing library.
// On non-Windows platforms, all operations are no-ops.
package winprint

import (
	"context"
	"image"
	"time"
)

// Logger is called for informational and error messages.
type Logger interface {
	Log(format string, args ...interface{})
	Error(format string, args ...interface{})
}

// TelemetryFunc is called for structured usage-tracking events.
type TelemetryFunc func(component, status, detail, extra string)

// ConfigFunc returns the current application settings.
type ConfigFunc func() Config

// Config holds the subset of application settings needed by WinPrintGo.
type Config struct {
	CurrentPrinter string
	Borderless     bool
	PhysicalOffsetX int
	PhysicalOffsetY int
}

// PrinterService is a no-op on non-Windows platforms.
type PrinterService struct{}

// Option configures a PrinterService (accepted but ignored on non-Windows).
type Option func(*PrinterService)

// WithLogger is accepted but ignored on non-Windows.
func WithLogger(l Logger) Option { return func(s *PrinterService) {} }

// WithTelemetry is accepted but ignored on non-Windows.
func WithTelemetry(t TelemetryFunc) Option { return func(s *PrinterService) {} }

// WithConfig is accepted but ignored on non-Windows.
func WithConfig(fn ConfigFunc) Option { return func(s *PrinterService) {} }

// WithTimeout is accepted but ignored on non-Windows.
func WithTimeout(d time.Duration) Option { return func(s *PrinterService) {} }

// WithQueueSize is accepted but ignored on non-Windows.
func WithQueueSize(n int) Option { return func(s *PrinterService) {} }

// New returns a no-op PrinterService.
func New(opts ...Option) *PrinterService { return &PrinterService{} }

// Start blocks until ctx is done (no-op worker).
func (s *PrinterService) Start(ctx context.Context) {}

// QueuePrint returns nil (printing not available on this platform).
func (s *PrinterService) QueuePrint(taskID string) chan<- image.Image { return nil }

// ListPrinters returns an empty list on non-Windows.
func (s *PrinterService) ListPrinters() ([]string, error) { return nil, nil }

// RefreshCache is a no-op on non-Windows.
func (s *PrinterService) RefreshCache() {}
