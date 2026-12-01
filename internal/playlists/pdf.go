package playlists

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// watermark is the band logo, light grey on a transparent background.
//
//go:embed assets/watermark.png
var watermark []byte

const (
	pageW, pageH = 210.0, 297.0 // A4, mm
	marginX      = 22.0
	marginTop    = 24.0
	marginBottom = 18.0
	ptToMM       = 25.4 / 72

	watermarkW = 95.0
	// watermarkRatio is the height / width of assets/watermark.png.
	watermarkRatio = 540.0 / 1352.0

	fontBold    = "GoBold"
	fontRegular = "GoRegular"
)

// RenderPDF writes the printable playlist: name, description, expected
// duration, the songs and, below a short line, the extra songs, with the
// band logo as a watermark. The page is A4 portrait; the song font is
// sized to keep the whole list on one page whenever it reasonably fits.
func RenderPDF(w io.Writer, p Playlist) error {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(marginX, marginTop, marginX)
	pdf.SetAutoPageBreak(true, marginBottom)
	pdf.SetTitle(p.Name, true)
	pdf.SetCreator("P.O.H web", true)

	pdf.AddUTF8FontFromBytes(fontBold, "", gobold.TTF)
	pdf.AddUTF8FontFromBytes(fontRegular, "", goregular.TTF)

	// Drawn in the page header, so it sits below the text and repeats
	// on every page.
	pdf.SetHeaderFuncMode(func() {
		pdf.RegisterImageOptionsReader("watermark", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(watermark))
		h := watermarkW * watermarkRatio
		pdf.ImageOptions("watermark", pageW-watermarkW-14, pageH-h-16, watermarkW, h, false,
			fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
	}, true)

	pdf.AddPage()

	contentW := pageW - 2*marginX
	y := marginTop

	// Title: as large as fits one line, wrapped when even the smallest
	// size is too wide.
	titleSize := 44.0
	for titleSize > 20 {
		pdf.SetFont(fontBold, "", titleSize)

		if pdf.GetStringWidth(p.Name) <= contentW {
			break
		}

		titleSize -= 2
	}

	pdf.SetFont(fontBold, "", titleSize)
	titleLine := titleSize * ptToMM * 1.2
	pdf.SetXY(marginX, y)
	pdf.MultiCell(contentW, titleLine, p.Name, "", "C", false)
	y = pdf.GetY() + 3

	if p.Description != "" {
		pdf.SetFont(fontRegular, "", 13)
		pdf.SetTextColor(70, 70, 70)
		pdf.SetXY(marginX, y)
		pdf.MultiCell(contentW, 6, p.Description, "", "C", false)
		y = pdf.GetY() + 2
	}

	if p.SongCount() > 0 {
		pdf.SetFont(fontRegular, "", 12)
		pdf.SetTextColor(110, 110, 110)
		pdf.SetXY(marginX, y)
		pdf.CellFormat(contentW, 6,
			fmt.Sprintf("Očakávaná dĺžka %s  ·  %s", FormatTotal(p.ExpectedDuration().Total), SongsLabel(p.SongCount())),
			"", 1, "C", false, 0, "")
		y = pdf.GetY() + 2
	}

	pdf.SetTextColor(0, 0, 0)
	y += 12

	renderSongs(pdf, p, y)

	if err := pdf.Error(); err != nil {
		return err
	}

	return pdf.Output(w)
}

// renderSongs draws the numbered song list starting at y. The font size
// is the largest (30..11 pt) at which the list fits the rest of the
// page; longer lists continue on the next page at the smallest size.
func renderSongs(pdf *fpdf.Fpdf, p Playlist, y float64) {
	const (
		maxSize   = 30.0
		minSize   = 11.0
		lineRatio = 1.85 // row height / font height
		// lineRows is the height of the "extra songs" separator in rows.
		lineRows = 0.9
	)

	rows := float64(p.SongCount())
	if len(p.Extra) > 0 {
		rows += lineRows
	}

	avail := pageH - marginBottom - y

	size := maxSize
	for size > minSize && rows*size*ptToMM*lineRatio > avail {
		size -= 1
	}

	rowH := size * ptToMM * lineRatio

	pdf.SetFont(fontBold, "", size)

	// Numbers share a column as wide as the widest number, so titles
	// line up. The block sits at a fixed indent like a printed setlist.
	numW := pdf.GetStringWidth(fmt.Sprintf("%d.", p.SongCount())) + 3
	numX := marginX + 8
	titleX := numX + numW
	titleW := pageW - marginX - titleX

	n := 0

	song := func(e Entry) {
		n++

		pdf.SetFont(fontBold, "", size)

		lines := pdf.SplitText(e.Title, titleW)
		if len(lines) == 0 {
			lines = []string{""}
		}

		// Keep a wrapped title together on one page.
		rowTop := pdf.GetY()
		if rowTop+float64(len(lines))*rowH > pageH-marginBottom {
			pdf.AddPage()
			rowTop = pdf.GetY()
		}

		pdf.SetXY(numX, rowTop)
		pdf.CellFormat(numW, rowH, fmt.Sprintf("%d.", n), "", 0, "L", false, 0, "")

		for i, line := range lines {
			pdf.SetXY(titleX, rowTop+float64(i)*rowH)
			pdf.CellFormat(titleW, rowH, strings.TrimSpace(line), "", 0, "L", false, 0, "")
		}

		pdf.SetXY(numX, rowTop+float64(len(lines))*rowH)
	}

	pdf.SetXY(numX, y)

	for _, e := range p.Main {
		song(e)
	}

	if len(p.Extra) > 0 {
		top := pdf.GetY()
		if top+rowH*lineRows > pageH-marginBottom {
			pdf.AddPage()
			top = pdf.GetY()
		}

		// The line between the main set and the extras.
		pdf.SetFillColor(0, 0, 0)
		pdf.Rect(titleX, top+rowH*lineRows/2-0.6, 16, 1.2, "F")
		pdf.SetXY(numX, top+rowH*lineRows)

		for _, e := range p.Extra {
			song(e)
		}
	}
}
