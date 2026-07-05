//go:build windows

package winprint

import "golang.org/x/sys/windows"

// GDI constants
const (
	logpixelsx        = 88
	logpixelsy        = 90
	horzres           = 8
	vertres           = 10
	physicaloffsetx   = 112
	physicaloffsety   = 113
	dibRGBColors      = 0
	srccopy           = 0x00CC0020
	printerEnumLocal  = 0x00000002
	printerEnumConns  = 0x00000004
)

// docInfo corresponds to Windows DOCINFOW.
type docInfo struct {
	CbSize       int32
	LpszDocName  *uint16
	LpszOutput   *uint16
	LpszDatatype *uint16
	FwType       uint32
}

// bitmapInfoHeader corresponds to Windows BITMAPINFOHEADER.
type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type rgbQuad struct {
	Blue     byte
	Green    byte
	Red      byte
	Reserved byte
}

// bitmapInfo corresponds to Windows BITMAPINFO.
type bitmapInfo struct {
	BmiHeader bitmapInfoHeader
	BmiColors [1]rgbQuad
}

// printerInfo4 corresponds to Windows PRINTER_INFO_4.
type printerInfo4 struct {
	PPrinterName *uint16
	PServerName  *uint16
}

// Windows DLL procs
var (
	modgdi32          = windows.NewLazySystemDLL("gdi32.dll")
	procCreateDCW     = modgdi32.NewProc("CreateDCW")
	procStartDocW     = modgdi32.NewProc("StartDocW")
	procStartPage     = modgdi32.NewProc("StartPage")
	procStretchDIBits = modgdi32.NewProc("StretchDIBits")
	procEndPage       = modgdi32.NewProc("EndPage")
	procEndDoc        = modgdi32.NewProc("EndDoc")
	procDeleteDC      = modgdi32.NewProc("DeleteDC")
	procGetDeviceCaps = modgdi32.NewProc("GetDeviceCaps")

	modWinspool            = windows.NewLazySystemDLL("winspool.drv")
	procGetDefaultPrinterW = modWinspool.NewProc("GetDefaultPrinterW")
	procEnumPrintersW      = modWinspool.NewProc("EnumPrintersW")
)
