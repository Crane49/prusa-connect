package main

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAnIconHasAnImageForEachTaskbarScale(t *testing.T) {
	t.Parallel()

	for _, file := range [][]byte{runningIcon, stoppedIcon} {
		// 16 pixels at 100 %, 20 at 125 %, and so on. 28 has no image of its
		// own, and gets the next larger one.
		for size, want := range map[int]int{16: 16, 20: 20, 24: 24, 28: 32, 32: 32, 300: 256} {
			data, err := pickImage(file, size)
			require.NoError(t, err)

			image, err := png.DecodeConfig(bytes.NewReader(data))
			require.NoError(t, err)
			require.Equal(t, want, image.Width)
		}
	}
}

func TestABrokenIconFileIsRefused(t *testing.T) {
	t.Parallel()

	for _, file := range [][]byte{nil, runningIcon[:20], runningIcon[:200]} {
		_, err := pickImage(file, 256)
		require.ErrorIs(t, err, errIconFile)
	}
}
