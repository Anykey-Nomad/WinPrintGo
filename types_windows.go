//go:build windows

package winprint

import "golang.org/x/sys/windows"

// GDI constants
const (
	logpixelsx = 88
	logpixelsy = 90
	horzres    = 8
	vertres    = 10
	// Добавляем индексы для физических размеров листа и отступов
	physicalwidth    = 110
	physicalheight   = 111
	physicaloffsetx  = 112
	physicaloffsety  = 113
	dibRGBColors     = 0
	srccopy          = 0x00CC0020
	printerEnumLocal = 0x00000002
	printerEnumConns = 0x00000004

	// DEVMODE DocumentProperties flags
	dmOutBuffer = 0x00000002
	dmInBuffer  = 0x00000008
	dmModify    = 0x00000008

	// DeviceCapabilities flags
	dcPapernames = 0x00000010
	dcPapersize  = 0x00000005
)

// devmodeW corresponds to Windows DEVMODEW (public fields only).
// The struct is variable-length: dmDriverExtra bytes follow the fixed part.
// We use a byte slice to handle the full allocation including driver data.
type devmodeWHeader struct {
	DmDeviceName       [32]uint16 // WCHAR[32] - printer/plotter name
	DmSpecVersion      uint16
	DmDriverVersion    uint16
	DmSize             uint16
	DmDriverExtra      uint16
	DmFields           uint32
	DmOrientation      int16
	DmPaperSize        int16
	DmPaperLength      int16
	DmPaperWidth       int16
	DmScale            int16
	DmCopies           int16
	DmDefaultSource    int16
	DmPrintQuality     int16
	DmColor            int16
	DmDuplex           int16
	DmYResolution      int16
	DmTTOption         int16
	DmCollate          int16
	DmFormName         [32]uint16
	DmLogPixels        uint16
	DmBitsPerPel       uint32
	DmPelsWidth        uint32
	DmPelsHeight       uint32
	DmDisplayFlags     uint32
	DmDisplayFrequency uint32
	// DM_ICMMETHOD through DM_ICMINTENT follow but we don't need them
}

// fixedDevmodeSize is the size of the fixed part of DEVMODEW.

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

	modWinspool             = windows.NewLazySystemDLL("winspool.drv")
	procGetDefaultPrinterW  = modWinspool.NewProc("GetDefaultPrinterW")
	procEnumPrintersW       = modWinspool.NewProc("EnumPrintersW")
	procOpenPrinterW        = modWinspool.NewProc("OpenPrinterW")
	procClosePrinter        = modWinspool.NewProc("ClosePrinter")
	procDocumentPropertiesW = modWinspool.NewProc("DocumentPropertiesW")
	procDeviceCapabilitiesW = modWinspool.NewProc("DeviceCapabilitiesW")
)
