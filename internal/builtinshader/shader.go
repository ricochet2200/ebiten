// Copyright 2022 The Ebitengine Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

//go:generate go run gen.go
//go:generate gofmt -s -w .

package builtinshader

import (
	"bytes"
	"sync"
)

type Filter int

const (
	FilterNearest Filter = iota
	FilterLinear
	FilterPixelated
)

const FilterCount = 3

type Address int

const (
	AddressUnsafe Address = iota
	AddressClampToZero
	AddressRepeat
)

const AddressCount = 3

var (
	shaders  [FilterCount][AddressCount][]byte
	shadersM sync.Mutex
)

// ShaderSource returns the built-in shader source based on the given parameters.
func ShaderSource(filter Filter, address Address) []byte {
	shadersM.Lock()
	defer shadersM.Unlock()

	if s := shaders[filter][address]; s != nil {
		return s
	}

	b := buildShaderSource(filter, address)
	shaders[filter][address] = b
	return b
}

// buildShaderSource assembles the built-in fragment shader by concatenating the
// fixed code blocks selected by the given parameters.
//
// This was previously rendered from a text/template. text/template depends on
// reflection that some Go toolchains do not implement: evaluating {{.Field}}
// goes through reflect.Value.MethodByName, and {{eq ...}} dispatches the eq
// builtin via reflect.Value.Call. TinyGo stubs both with a panic, so the
// template panicked on the first draw (the first ShaderSource call) of any
// TinyGo build. Building the string directly removes that dependency — and a
// text/template parse+execute on first use of each variant — while producing
// byte-identical output.
func buildShaderSource(filter Filter, address Address) []byte {
	var b bytes.Buffer

	b.WriteString("//kage:unit pixels\n\npackage main\n\n")

	if address == AddressRepeat {
		b.WriteString("\nfunc adjustSrcPosForAddressRepeat(p vec2) vec2 {\n\torigin := imageSrc0Origin()\n\tsize := imageSrc0Size()\n\treturn mod(p - origin, size) + origin\n}\n")
	}

	b.WriteString("\n\nfunc Fragment(dstPos vec4, srcPos vec2, color vec4) vec4 {\n")

	if filter == FilterNearest {
		b.WriteString("\n")
		switch address {
		case AddressUnsafe:
			b.WriteString("\n\tclr := imageSrc0UnsafeAt(srcPos)\n")
		case AddressClampToZero:
			b.WriteString("\n\tclr := imageSrc0At(srcPos)\n")
		case AddressRepeat:
			b.WriteString("\n\tclr := imageSrc0At(adjustSrcPosForAddressRepeat(srcPos))\n")
		}
		b.WriteString("\n")
	} else {
		b.WriteString("\n")
		switch filter {
		case FilterLinear:
			b.WriteString("\n\tp0 := srcPos - 1/2.0\n\tp1 := srcPos + 1/2.0\n")
		case FilterPixelated:
			b.WriteString("\n\t// inversedScale is the size of the region on the source image.\n\t// The size is the inverse of the geometry-matrix scale.\n\tinversedScale := vec2(abs(dfdx(srcPos.x)), abs(dfdy(srcPos.y)))\n\t// Cap the inversedScale to 1 as dfdx/dfdy is not accurate on some machines (#3182).\n\tinversedScale = min(inversedScale, vec2(1))\n\tp0 := srcPos - inversedScale/2.0\n\tp1 := srcPos + inversedScale/2.0\n")
		}

		b.WriteString("\n\n")

		if address == AddressRepeat {
			b.WriteString("\n\tp0 = adjustSrcPosForAddressRepeat(p0)\n\tp1 = adjustSrcPosForAddressRepeat(p1)\n")
		}

		b.WriteString("\n\n")

		if address == AddressUnsafe {
			b.WriteString("\n\tc0 := imageSrc0UnsafeAt(p0)\n\tc1 := imageSrc0UnsafeAt(vec2(p1.x, p0.y))\n\tc2 := imageSrc0UnsafeAt(vec2(p0.x, p1.y))\n\tc3 := imageSrc0UnsafeAt(p1)\n")
		} else {
			b.WriteString("\n\tc0 := imageSrc0At(p0)\n\tc1 := imageSrc0At(vec2(p1.x, p0.y))\n\tc2 := imageSrc0At(vec2(p0.x, p1.y))\n\tc3 := imageSrc0At(p1)\n")
		}

		b.WriteString("\n\n")

		switch filter {
		case FilterLinear:
			b.WriteString("\n\trate := fract(p1)\n")
		case FilterPixelated:
			b.WriteString("\n\trate := clamp(fract(p1)/inversedScale, 0, 1)\n")
		}
		b.WriteString("\n\tclr := mix(mix(c0, c1, rate.x), mix(c2, c3, rate.x), rate.y)\n")
	}

	b.WriteString("\n\n\t// Apply the color scale.\n\tclr *= color\n\n\treturn clr\n}\n\n")

	return b.Bytes()
}

//ebitengine:shadersource
const ClearShaderSource = `//kage:unit pixels

package main

func Fragment() vec4 {
	return vec4(0)
}
`
