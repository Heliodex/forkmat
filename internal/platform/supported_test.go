// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package platform_test

import (
	"testing"

	"forkmat/internal/platform"
)

func TestMustLinkExternalWithoutHostObj(t *testing.T) {
	for _, tt := range []struct {
		goos, goarch string
		want bool
	}{
		{
			goos: "android",
			goarch: "arm64",
			want: false,
		},
		{
			goos: "android",
			goarch: "amd64",
			want: true,
		},
		{
			goos: "android",
			goarch: "386",
			want: true,
		},
		{
			goos: "android",
			goarch: "arm",
			want: true,
		},
		{
			goos: "ios",
			goarch: "arm64",
			want: true,
		},
		{
			goos: "aix",
			goarch: "ppc64",
			want: true,
		},
		{
			goos: "linux",
			goarch: "mips64le",
			want: true,
		},
		{
			goos: "dragonfly",
			goarch: "amd64",
			want: true,
		},
		{
			goos: "linux",
			goarch: "amd64",
			want: false,
		},
		{
			goos: "darwin",
			goarch: "arm64",
			want: false,
		},
		{
			goos: "windows",
			goarch: "amd64",
			want: false,
		},
	} {
		if got := platform.MustLinkExternalWithoutHostObj(tt.goos, tt.goarch); got != tt.want {
			t.Errorf("MustLinkExternalWithoutHostObj(%q, %q) = %v, want %v", tt.goos, tt.goarch, got, tt.want)
		}
	}

	// Without host objects, external linking is always required whenever
	// it is required without cgo, is never required where it is not
	// required with host objects, and otherwise only android/arm64 differs.
	for _, p := range platform.List {
		withoutCgo := platform.MustLinkExternal(p.GOOS, p.GOARCH, false)
		withHostObj := platform.MustLinkExternal(p.GOOS, p.GOARCH, true)
		withoutHostObj := platform.MustLinkExternalWithoutHostObj(p.GOOS, p.GOARCH)

		if withoutCgo && !withoutHostObj {
			t.Errorf("%s: MustLinkExternal(withCgo=false) = true, but MustLinkExternalWithoutHostObj = false", p)
		}

		if withoutHostObj && !withHostObj {
			t.Errorf("%s: MustLinkExternalWithoutHostObj = true, but MustLinkExternal(withCgo=true) = false", p)
		}

		if withoutHostObj != withHostObj && p != (platform.OSArch{
			GOOS: "android",
			GOARCH: "arm64",
		}) {
			t.Errorf("%s: MustLinkExternalWithoutHostObj = %v, MustLinkExternal(withCgo=true) = %v", p, withoutHostObj, withHostObj)
		}
	}
}
