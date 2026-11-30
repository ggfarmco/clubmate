package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDisplayTypeComesFromFamilyAndPixelSizeInEitherOrientation(t *testing.T) {
	tests := []struct {
		name   string
		family string
		width  int
		height int
		want   string
	}{
		{name: "iPhone 6.9 portrait", family: "iphone", width: 1320, height: 2868, want: "APP_IPHONE_67"},
		{name: "iPhone 6.9 landscape", family: "iphone", width: 2868, height: 1320, want: "APP_IPHONE_67"},
		{name: "iPhone 6.5", family: "iphone", width: 1284, height: 2778, want: "APP_IPHONE_65"},
		{name: "iPad 13", family: "ipad", width: 2064, height: 2752, want: "APP_IPAD_PRO_3GEN_129"},
		{name: "iPad 11", family: "ipad", width: 1668, height: 2388, want: "APP_IPAD_PRO_3GEN_11"},
		{name: "iPad size in iphone folder", family: "iphone", width: 2064, height: 2752},
		{name: "unknown size", family: "ipad", width: 1000, height: 1000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := displayType(tt.family, tt.width, tt.height)
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.want != "", ok)
		})
	}
}
