//go:build windows

// Package winprint provides a standalone Windows GDI printing library.
//
// It manages a printer device context (DC) cache, a sequential print worker,
// and NRGBA→BGR image conversion. The package has zero dependencies on
// application-specific types — all configuration is injected via callbacks.
package winprint

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ---------------------------------------------------------------------------
// Logger / Telemetry interfaces
// ---------------------------------------------------------------------------

// Logger is called for informational and error messages.
type Logger interface {
	Log(format string, args ...interface{})
	Error(format string, args ...interface{})
}

// TelemetryFunc is called for structured usage-tracking events.
// Signature: TelemetryFunc(component, status, detail, extra)
type TelemetryFunc func(component, status, detail, extra string)

// ConfigFunc returns the current application settings.
// WinPrintGo only reads the CurrentPrinter field.
type ConfigFunc func() Config

// Config holds the subset of application settings needed by WinPrintGo.
type Config struct {
	// CurrentPrinter overrides automatic default-printer detection.
	// Empty string means "use system default".
	CurrentPrinter string

	// Borderless enables borderless (edge-to-edge) printing by selecting
	// a paper size with "Borderless" in its name via DEVMODE manipulation.
	// If no borderless paper size is found for the printer, falls back to
	// normal printing with no error.
	Borderless bool

	// PhysicalOffsetX/Y override the printer-reported physical offsets (pixels).
	// When non-zero, these values replace the GDI GetDeviceCaps values.
	PhysicalOffsetX int
	PhysicalOffsetY int
}

// ---------------------------------------------------------------------------
// PrinterService
// ---------------------------------------------------------------------------

// PrinterService manages Windows GDI printing for an application.
type PrinterService struct {
	logger    Logger
	telemetry TelemetryFunc
	config    ConfigFunc
	timeout   time.Duration
	queueSize int

	printQueue chan *printTask

	// Printer cache
	cachedPrinterName string
	cachedPrinterErr  error
	cacheMutex        sync.RWMutex
}

// Option configures a PrinterService.
type Option func(*PrinterService)

// WithLogger sets the logger for the printer service.
func WithLogger(l Logger) Option {
	return func(s *PrinterService) { s.logger = l }
}

// WithTelemetry sets the telemetry callback.
func WithTelemetry(t TelemetryFunc) Option {
	return func(s *PrinterService) { s.telemetry = t }
}

// WithConfig sets the configuration provider.
func WithConfig(fn ConfigFunc) Option {
	return func(s *PrinterService) { s.config = fn }
}

// WithTimeout sets the maximum time allowed for a single GDI print call.
// If a GDI call hangs (StartDoc, StretchDIBits, etc.), the worker will
// abandon the task after this duration. Default: 30s.
func WithTimeout(d time.Duration) Option {
	return func(s *PrinterService) { s.timeout = d }
}

// WithQueueSize sets the print queue capacity. Default: 10.
func WithQueueSize(n int) Option {
	return func(s *PrinterService) { s.queueSize = n }
}

// New creates a new PrinterService. Call Start to begin processing.
func New(opts ...Option) *PrinterService {
	s := &PrinterService{
		timeout:   30 * time.Second,
		queueSize: 10,
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Start launches the printer cache updater and the sequential print worker.
// It blocks until ctx is cancelled.
func (s *PrinterService) Start(ctx context.Context) {
	s.printQueue = make(chan *printTask, s.queueSize)
	s.log("WinPrint: Service Started")
	go s.cacheUpdater(ctx)
	s.printerWorker(ctx)
}

// QueuePrint queues an image for printing. The returned channel receives
// exactly one image; the caller should send the image and close the channel
// (or just send — the channel is buffered with capacity 1).
//
// Returns nil if the queue is full or no printer is available.
func (s *PrinterService) QueuePrint(taskID string) chan<- image.Image {
	printer, err := s.getDefaultPrinter()
	if err != nil || printer == "" {
		s.RefreshCache()
		printer, _ = s.getDefaultPrinter()
	}

	// Read current borderless setting.
	var borderless bool
	if s.config != nil {
		cfg := s.config()
		borderless = cfg.Borderless
	}

	s.debug("QueuePrint: Task %s -> '%s' borderless=%v", taskID, printer, borderless)

	t := &printTask{
		ID:          taskID,
		PrinterName: printer,
		Borderless:  borderless,
		InImg:       make(chan image.Image, 1),
	}

	q := s.printQueue
	if q == nil {
		s.error("QueuePrint: service not started")
		return nil
	}
	select {
	case q <- t:
	default:
		s.error("QueuePrint: queue full")
		return nil
	}
	return t.InImg
}

// ListPrinters returns the names of all installed printers.
func (s *PrinterService) ListPrinters() ([]string, error) {
	flags := uint32(printerEnumLocal | printerEnumConns)
	var needed, returned uint32
	procEnumPrintersW.Call(
		uintptr(flags), 0, 4,
		0, 0,
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&returned)),
	)
	if needed == 0 {
		return []string{}, nil
	}
	buf := make([]byte, needed)
	ret, _, _ := procEnumPrintersW.Call(
		uintptr(flags), 0, 4,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(needed),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&returned)),
	)
	if ret == 0 {
		return nil, fmt.Errorf("EnumPrintersW failed")
	}
	count := int(returned)
	entries := (*[1 << 20]printerInfo4)(unsafe.Pointer(&buf[0]))[:count:count]
	printers := make([]string, 0, count)
	for _, e := range entries {
		name := windows.UTF16PtrToString(e.PPrinterName)
		if name != "" {
			printers = append(printers, name)
		}
	}
	return printers, nil
}

// RefreshCache forces an update of the cached default printer name.
// InvalidateDC forces the printer worker to recreate the device context
// on the next print job. Call this after changing printer settings that
// affect the DC (e.g. PhysicalOffsetX/Y).
func (s *PrinterService) InvalidateDC() {
	s.printQueue <- nil // nil task signals DC invalidation
}

func (s *PrinterService) RefreshCache() {
	printer, err := s.getDefaultPrinterActual()

	s.cacheMutex.RLock()
	oldPrinter := s.cachedPrinterName
	s.cacheMutex.RUnlock()

	if printer != oldPrinter {
		s.debug("WinPrint: Printer changed: '%s' -> '%s'", oldPrinter, printer)
	}

	s.cacheMutex.Lock()
	s.cachedPrinterName = printer
	s.cachedPrinterErr = err
	s.cacheMutex.Unlock()
}

// ---------------------------------------------------------------------------
// Internal: printer cache
// ---------------------------------------------------------------------------

func (s *PrinterService) cacheUpdater(ctx context.Context) {
	s.RefreshCache()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.RefreshCache()
		}
	}
}

func (s *PrinterService) getDefaultPrinter() (string, error) {
	s.cacheMutex.RLock()
	defer s.cacheMutex.RUnlock()
	return s.cachedPrinterName, s.cachedPrinterErr
}

func (s *PrinterService) getDefaultPrinterActual() (string, error) {
	if s.config != nil {
		cfg := s.config()
		if cfg.CurrentPrinter != "" {
			return cfg.CurrentPrinter, nil
		}
	}
	var size uint32
	r0, _, err := procGetDefaultPrinterW.Call(0, uintptr(unsafe.Pointer(&size)))
	if r0 == 0 && err != windows.ERROR_INSUFFICIENT_BUFFER {
		return "", err
	}
	buf := make([]uint16, size)
	r0, _, err = procGetDefaultPrinterW.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r0 == 0 {
		return "", err
	}
	return windows.UTF16ToString(buf), nil
}

// ---------------------------------------------------------------------------
// Internal: printer worker
// ---------------------------------------------------------------------------

// printTask is an internal print job. Not exported — callers use QueuePrint.
type printTask struct {
	ID          string
	PrinterName string
	Borderless  bool
	InImg       chan image.Image
}

func (s *PrinterService) printerWorker(ctx context.Context) {
	s.log("WinPrint: Worker started")

	var cachedPrinter string
	var cachedBorderless bool
	var cachedHDC uintptr

	closeCachedDC := func() {
		if cachedHDC != 0 {
			deleteDC(cachedHDC)
			cachedHDC = 0
			cachedPrinter = ""
			cachedBorderless = false
		}
	}
	defer closeCachedDC()

	for {
		select {
		case <-ctx.Done():
			return
		case t, ok := <-s.printQueue:
				if !ok {
					return
				}

				// nil task = DC invalidation signal.
				if t == nil {
					closeCachedDC()
					s.debug("Printer: DC invalidated")
					continue
				}

				printerName := t.PrinterName
				if printerName == "" {
					printerName = "(default)"
				}

				// Get or create DC for current printer + borderless mode.
				if cachedPrinter != printerName || cachedBorderless != t.Borderless || cachedHDC == 0 {
					closeCachedDC()
				var hdc uintptr
				var err error
				if t.Borderless {
					hdc, err = openPrinterDCBorderless(printerName)
				} else {
					hdc, err = openPrinterDCByName(printerName)
				}
				if err != nil {
					s.error("Printer: OpenDC failed for '%s' (borderless=%v): %v", printerName, t.Borderless, err)
					s.telem("WinPrint", "error",
						fmt.Sprintf("OpenDC → %s borderless=%v", printerName, t.Borderless), err.Error())
					continue
				}
				cachedHDC = hdc
				cachedPrinter = printerName
				cachedBorderless = t.Borderless
				s.log("Printer: DC created for '%s' (borderless=%v)", printerName, t.Borderless)
			}

			// Process task with timeout.
			done := make(chan struct{})
			go func() {
				defer close(done)
				s.processTask(ctx, t, printerName, cachedHDC)
			}()

			select {
			case <-ctx.Done():
				closeCachedDC()
				return
			case <-done:
				// Normal completion — DC stays open for next job.
			case <-time.After(s.timeout):
				s.error("Printer[%s]: timeout after %v — GDI call likely hung. Abandoning task.",
					t.ID, s.timeout)
				s.telem("WinPrint", "error",
					fmt.Sprintf("%s → %s (timeout %v)", t.ID, printerName, s.timeout),
					"GDI завис")
				// DC may be stuck in a GDI call; invalidate so the next task gets a fresh one.
				cachedHDC = 0
				cachedPrinter = ""
			}
		}
	}
}

func (s *PrinterService) processTask(ctx context.Context, t *printTask, printerName string, hdc uintptr) {
	s.telem("WinPrint", "running", fmt.Sprintf("%s → %s", t.ID, printerName), "")

	if err := startDoc(hdc, t.ID); err != nil {
		s.error("Printer[%s]: StartDoc failed: %v", t.ID, err)
		return
	}

	r1, _, _ := procStartPage.Call(hdc)
	if r1 <= 0 {
		endDoc(hdc)
		return
	}

	var img image.Image
	select {
	case <-ctx.Done():
		procEndPage.Call(hdc)
		endDoc(hdc)
		return
	case im, ok := <-t.InImg:
		if !ok {
			procEndPage.Call(hdc)
			endDoc(hdc)
			return
		}
		img = im
	}

	if err := s.drawImageOnDC(hdc, img); err != nil {
		s.telem("WinPrint", "error", fmt.Sprintf("%s → %s", t.ID, printerName), err.Error())
		s.error("Printer[%s]: Draw failed: %v", t.ID, err)
	}

	procEndPage.Call(hdc)
	endDoc(hdc)
	// NOTE: DC is NOT deleted here — printerWorker keeps it open for the next job.

	bounds := img.Bounds()
	s.telem("WinPrint", "ok",
		fmt.Sprintf("%s → %s · %dx%d", t.ID, printerName, bounds.Dx(), bounds.Dy()), "")
}

// ---------------------------------------------------------------------------
// Internal: GDI operations
// ---------------------------------------------------------------------------

func openPrinterDCByName(printerName string) (uintptr, error) {
	return openPrinterDCEx(printerName, false)
}

func openPrinterDCBorderless(printerName string) (uintptr, error) {
	return openPrinterDCEx(printerName, true)
}

// openPrinterDCEx creates a printer DC. When borderless is true, it attempts
// to find a paper size with "Borderless" in its name via DeviceCapabilities
// and uses DocumentProperties to set it in the DEVMODE before creating the DC.
func openPrinterDCEx(printerName string, borderless bool) (uintptr, error) {
	if printerName == "" {
		return 0, fmt.Errorf("printer name empty")
	}
	if !borderless {
		// Simple CreateDCW - uses printer default paper (A4 in Windows settings).
		driverPtr, _ := windows.UTF16PtrFromString("WINSPOOL")
		devicePtr, _ := windows.UTF16PtrFromString(printerName)
		hdcPtr, _, lastErr := procCreateDCW.Call(
			uintptr(unsafe.Pointer(driverPtr)),
			uintptr(unsafe.Pointer(devicePtr)),
			0, 0,
		)
		if hdcPtr == 0 {
			return 0, fmt.Errorf("CreateDCW failed: %v", lastErr)
		}
		return hdcPtr, nil
	}

	// Borderless path: find a "Borderless" paper size via DEVMODE.
	hdc, err := createDCBorderless(printerName)
	if err != nil {
		// Fallback: simple CreateDCW if borderless fails.
		fmt.Printf("[WinPrint] Borderless not available for '%s': %v\n", printerName, err)
		driverPtr, _ := windows.UTF16PtrFromString("WINSPOOL")
		devicePtr, _ := windows.UTF16PtrFromString(printerName)
		hdc2, _, lastErr := procCreateDCW.Call(
			uintptr(unsafe.Pointer(driverPtr)),
			uintptr(unsafe.Pointer(devicePtr)),
			0, 0,
		)
		if hdc2 == 0 {
			return 0, fmt.Errorf("CreateDCW fallback failed: %v", lastErr)
		}
		return hdc2, nil
	}
	return hdc, nil
}
func createDCBorderless(printerName string) (uintptr, error) {
	namePtr, _ := windows.UTF16PtrFromString(printerName)

	// 1. Open printer handle.
	var hPrinter uintptr
	r0, _, err := procOpenPrinterW.Call(
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(unsafe.Pointer(&hPrinter)),
		0,
	)
	if r0 == 0 {
		return 0, fmt.Errorf("OpenPrinterW failed: %v", err)
	}
	defer procClosePrinter.Call(hPrinter)

	// 2. Get current DEVMODE.
	r0, _, _ = procDocumentPropertiesW.Call(0, hPrinter, 0, 0, 0, 0)
	if r0 <= 0 {
		return 0, fmt.Errorf("DocumentPropertiesW size query failed")
	}
	buf := make([]byte, uint32(r0))
	r0, _, err = procDocumentPropertiesW.Call(
		0, hPrinter,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&buf[0])),
		0,
		dmOutBuffer,
	)
	if r0 <= 0 {
		return 0, fmt.Errorf("DocumentPropertiesW GET failed: %v", err)
	}

	// 3. Enumerate paper sizes to find "Borderless" variant.
	// DeviceCapabilities with DC_PAPERNAMES returns paper name strings (64 chars each).
	nameCount, _, _ := procDeviceCapabilitiesW.Call(
		uintptr(unsafe.Pointer(namePtr)),
		0, uintptr(dcPapernames), 0, 0,
	)
	if nameCount <= 0 {
		return 0, fmt.Errorf("no paper sizes found for '%s'", printerName)
	}

	// Paper names: each is 64 uint16 chars = 128 bytes.
	paperNamesBuf := make([]byte, int(nameCount)*128)
	// Paper sizes (DMUNI_10TH_MM): each is POINT struct (8 bytes).
	paperSizesBuf := make([]byte, int(nameCount)*8)

	procDeviceCapabilitiesW.Call(
		uintptr(unsafe.Pointer(namePtr)),
		0, uintptr(dcPapernames),
		uintptr(unsafe.Pointer(&paperNamesBuf[0])),
		uintptr(unsafe.Pointer(&paperSizesBuf[0])),
	)

	// Scan for "Borderless" paper name.
	found := false
	for i := 0; i < int(nameCount); i++ {
		nameBytes := paperNamesBuf[i*128 : (i+1)*128]
		// Convert UTF16 to string for inspection.
		name16 := (*[64]uint16)(unsafe.Pointer(&nameBytes[0]))
		name := windows.UTF16ToString(name16[:])
		if len(name) > 0 {
			// Check if the name contains "Borderless" or "Без полей" (case-insensitive).
			if containsIgnoreCase(name, "borderless") || containsIgnoreCase(name, "без полей") {
				// Set this paper size index (1-based) in DEVMODE.
				dm := (*devmodeWHeader)(unsafe.Pointer(&buf[0]))
				dm.DmPaperSize = int16(i + 1)
				dm.DmFields |= 0x00000001 // DM_PAPERSIZE
				found = true
				fmt.Printf("[WinPrint] Borderless paper found: '%s' (index %d)\n", name, i+1)
				break
			}
		}
	}
	if !found {
		return 0, fmt.Errorf("no borderless paper size found for '%s'", printerName)
	}

	// 5. Validate and apply DEVMODE changes.
	r0, _, err = procDocumentPropertiesW.Call(
		0, hPrinter,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(dmInBuffer|dmModify),
		0,
	)
	if r0 <= 0 {
		return 0, fmt.Errorf("DocumentPropertiesW VALIDATE failed: %v", err)
	}

	// 6. Create DC with modified DEVMODE.
	driverPtr, _ := windows.UTF16PtrFromString("WINSPOOL")
	hdcPtr, _, lastErr := procCreateDCW.Call(
		uintptr(unsafe.Pointer(driverPtr)),
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if hdcPtr == 0 {
		return 0, fmt.Errorf("CreateDCW with borderless DEVMODE failed: %v", lastErr)
	}

	return hdcPtr, nil
}

func containsIgnoreCase(s, substr string) bool {
	if len(substr) > len(s) {
		return false
	}
	for i := 0; i <= len(s)-len(substr); i++ {
		match := true
		for j := 0; j < len(substr); j++ {
			c := s[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}
			d := substr[j]
			if d >= 'A' && d <= 'Z' {
				d += 32
			}
			if c != d {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func deleteDC(hdc uintptr) { procDeleteDC.Call(hdc) }

func startDoc(hdc uintptr, taskID string) error {
	namePtr, err := windows.UTF16PtrFromString(taskID)
	if err != nil {
		return err
	}
	di := docInfo{
		CbSize:      int32(unsafe.Sizeof(docInfo{})),
		LpszDocName: namePtr,
	}
	ret, _, err := procStartDocW.Call(hdc, uintptr(unsafe.Pointer(&di)))
	if ret <= 0 {
		return fmt.Errorf("StartDocW failed: %v", err)
	}
	return nil
}

func endDoc(hdc uintptr) { procEndDoc.Call(hdc) }

// drawImageOnDC uses a "Bottom-Up" DIB (the Windows GDI standard).
func (s *PrinterService) drawImageOnDC(hdc uintptr, img image.Image) error {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()

	s.debug("WinPrint: Preparing image %dx%d (Bottom-Up BGR)...", width, height)

	// 1. Row alignment to 4 bytes — reuse pooled BGR buffer.
	rowSize := (width*3 + 3) &^ 3
	pix := getBGRBuffer(rowSize * height)
	defer putBGRBuffer(&pix)

	// If img is already *image.NRGBA use it directly, otherwise convert.
	var nrgba *image.NRGBA
	if n, ok := img.(*image.NRGBA); ok {
		nrgba = n
	} else {
		nrgba = image.NewNRGBA(bounds)
		draw.Draw(nrgba, bounds, img, bounds.Min, draw.Src)
	}

	// 2. Convert NRGBA → Bottom-Up BGR with premultiplied alpha.
	NRGBAToBGR(nrgba, pix, rowSize, width, height)

	// 3. Get PHYSICAL page dimensions and offsets (Для печати от края до края).
	ret, _, _ := procGetDeviceCaps.Call(hdc, uintptr(physicalwidth))
	physW := int(ret)
	ret, _, _ = procGetDeviceCaps.Call(hdc, uintptr(physicalheight))
	physH := int(ret)

	ret, _, _ = procGetDeviceCaps.Call(hdc, uintptr(physicaloffsetx))
	offX := int(ret)
	ret, _, _ = procGetDeviceCaps.Call(hdc, uintptr(physicaloffsety))
	offY := int(ret)

	// Apply config overrides if set.
	if s.config != nil {
		cfg := s.config()
		if cfg.PhysicalOffsetX != 0 {
			offX = cfg.PhysicalOffsetX
		}
		if cfg.PhysicalOffsetY != 0 {
			offY = cfg.PhysicalOffsetY
		}
	}

	// Защита от кривых или виртуальных драйверов (например, PDF принтеров).
	// Если драйвер не отдает физические размеры, откатываемся к печатной области.
	if physW == 0 || physH == 0 {
		ret, _, _ = procGetDeviceCaps.Call(hdc, uintptr(horzres))
		physW = int(ret)
		ret, _, _ = procGetDeviceCaps.Call(hdc, uintptr(vertres))
		physH = int(ret)
		offX, offY = 0, 0
	}

	s.debug("WinPrint: Physical Size = %dx%d, Offset = %dx%d", physW, physH, offX, offY)

	// 4. Scale (Fill / Кадрирование).
	// Гарантирует покрытие всего физического листа А4 без белых полей.
	scaleX := float64(physW) / float64(width)
	scaleY := float64(physH) / float64(height)

	scale := scaleX
	if scaleY > scaleX {
		scale = scaleY
	}

	destW := int(float64(width) * scale)
	destH := int(float64(height) * scale)

	// 5. Center & Offset
	// Центрируем относительно ФИЗИЧЕСКОГО листа, а затем ВЫЧИТАЕМ физический отступ.
	destX := (physW-destW)/2 - offX
	destY := (physH-destH)/2 - offY

	s.debug("WinPrint: Dest=(%d,%d) Size=%dx%d", destX, destY, destW, destH)

	// 6. BITMAPINFO (Positive Height = Bottom-Up).
	var bmi bitmapInfo
	bmi.BmiHeader.BiSize = uint32(unsafe.Sizeof(bmi.BmiHeader))
	bmi.BmiHeader.BiWidth = int32(width)
	bmi.BmiHeader.BiHeight = int32(height) // Positive!
	bmi.BmiHeader.BiPlanes = 1
	bmi.BmiHeader.BiBitCount = 24
	bmi.BmiHeader.BiCompression = 0
	bmi.BmiHeader.BiSizeImage = uint32(len(pix))

	ret, _, err := procStretchDIBits.Call(
		hdc,
		uintptr(destX), uintptr(destY),
		uintptr(destW), uintptr(destH),
		0, 0,
		uintptr(width), uintptr(height),
		uintptr(unsafe.Pointer(&pix[0])),
		uintptr(unsafe.Pointer(&bmi)),
		uintptr(dibRGBColors),
		uintptr(srccopy),
	)
	if ret == 0 {
		return fmt.Errorf("StretchDIBits failed: %v", err)
	}

	s.debug("WinPrint: StretchDIBits (Bottom-Up) OK")
	return nil
}

// ---------------------------------------------------------------------------
// Internal: logging helpers
// ---------------------------------------------------------------------------

func (s *PrinterService) log(format string, args ...interface{}) {
	if s.logger != nil {
		s.logger.Log(format, args...)
	}
}

func (s *PrinterService) error(format string, args ...interface{}) {
	if s.logger != nil {
		s.logger.Error(format, args...)
	}
}

func (s *PrinterService) debug(format string, args ...interface{}) {
	fmt.Printf("[DEBUG] "+format+"\n", args...)
}

func (s *PrinterService) telem(component, status, detail, extra string) {
	if s.telemetry != nil {
		s.telemetry(component, status, detail, extra)
	}
}

// ---------------------------------------------------------------------------
// Internal: BGR buffer pool
// ---------------------------------------------------------------------------

var bgrBufferPool = sync.Pool{}

func getBGRBuffer(size int) []byte {
	if ipp, ok := bgrBufferPool.Get().(*[]byte); ok && cap(*ipp) >= size {
		return (*ipp)[:size]
	}
	return make([]byte, size)
}

func putBGRBuffer(b *[]byte) {
	if b != nil && cap(*b) >= 4096 {
		bgrBufferPool.Put(b)
	}
}
