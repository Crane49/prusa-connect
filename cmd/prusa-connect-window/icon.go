package main

import (
	_ "embed"
	"encoding/binary"
	"errors"
)

// runningIcon shows a server that answers. The installer gives it to the
// Start menu too.
//
//go:embed running.ico
var runningIcon []byte

// stoppedIcon is the same mark in grey, for a server that does not answer.
//
//go:embed stopped.ico
var stoppedIcon []byte

const (
	iconHeaderSize = 6
	iconEntrySize  = 16
	// iconFullSize is the size a width byte of zero stands for.
	iconFullSize = 256
)

var errIconFile = errors.New("the icon file is not a readable .ico")

// pickImage returns the image of an .ico file that fits a size in pixels: the
// smallest one at least that wide, or else the widest.
func pickImage(file []byte, size int) ([]byte, error) {
	if len(file) < iconHeaderSize {
		return nil, errIconFile
	}

	count := int(binary.LittleEndian.Uint16(file[4:]))
	if count == 0 || len(file) < iconHeaderSize+count*iconEntrySize {
		return nil, errIconFile
	}

	var (
		best  []byte
		width int
	)

	for index := range count {
		entry := file[iconHeaderSize+index*iconEntrySize:]

		wide := int(entry[0])
		if wide == 0 {
			wide = iconFullSize
		}

		length := int(binary.LittleEndian.Uint32(entry[8:]))
		offset := int(binary.LittleEndian.Uint32(entry[12:]))

		if offset > len(file) || length > len(file)-offset {
			return nil, errIconFile
		}

		closer := wide >= size && wide < width
		if best == nil || closer || (width < size && wide > width) {
			best, width = file[offset:offset+length], wide
		}
	}

	return best, nil
}
