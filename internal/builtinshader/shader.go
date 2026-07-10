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

const (
	UniformColorMBody        = "ColorMBody"
	UniformColorMTranslation = "ColorMTranslation"
)

var (
	shaders  [FilterCount][AddressCount][2][]byte
	shadersM sync.Mutex
)

// buildShaderSource writes the built-in Kage shader source for the given
// parameters into buf.
//
// This was previously rendered from a text/template. text/template evaluates
// {{.Field}} and the {{eq}} builtin through reflection — reflect.Value.Call and
// friends — which TinyGo does not implement, so any binary that reached this
// code panicked at runtime under a TinyGo build. Emitting the source directly
// removes that dependency (and the parse+execute cost on first use of each
// variant) while producing byte-for-byte the same output as the old template;
// shader_equiv_test.go pins that equivalence across every parameter combination.
//
// The control flow below mirrors the original template line for line; the
// literal chunks — including the blank lines the template emitted around its
// actions — are reproduced exactly.
func buildShaderSource(buf *bytes.Buffer, filter Filter, address Address, useColorM bool) {
	buf.WriteString("//kage:unit pixels\n\npackage main\n\n")

	if useColorM {
		buf.WriteString("\nvar ColorMBody mat4\nvar ColorMTranslation vec4\n")
	}
	buf.WriteString("\n\n")

	if address == AddressRepeat {
		buf.WriteString("\nfunc adjustSrcPosForAddressRepeat(p vec2) vec2 {\n\torigin := imageSrc0Origin()\n\tsize := imageSrc0Size()\n\treturn mod(p - origin, size) + origin\n}\n")
	}
	buf.WriteString("\n\nfunc Fragment(dstPos vec4, srcPos vec2, color vec4) vec4 {\n")

	if filter == FilterNearest {
		buf.WriteString("\n")
		switch address {
		case AddressUnsafe:
			buf.WriteString("\n\tclr := imageSrc0UnsafeAt(srcPos)\n")
		case AddressClampToZero:
			buf.WriteString("\n\tclr := imageSrc0At(srcPos)\n")
		case AddressRepeat:
			buf.WriteString("\n\tclr := imageSrc0At(adjustSrcPosForAddressRepeat(srcPos))\n")
		}
		buf.WriteString("\n")
	} else {
		buf.WriteString("\n")
		switch filter {
		case FilterLinear:
			buf.WriteString("\n\tp0 := srcPos - 1/2.0\n\tp1 := srcPos + 1/2.0\n")
		case FilterPixelated:
			buf.WriteString("\n\t// inversedScale is the size of the region on the source image.\n\t// The size is the inverse of the geometry-matrix scale.\n\tinversedScale := vec2(abs(dfdx(srcPos.x)), abs(dfdy(srcPos.y)))\n\t// Cap the inversedScale to 1 as dfdx/dfdy is not accurate on some machines (#3182).\n\tinversedScale = min(inversedScale, vec2(1))\n\tp0 := srcPos - inversedScale/2.0\n\tp1 := srcPos + inversedScale/2.0\n")
		}
		buf.WriteString("\n\n")

		if address == AddressRepeat {
			buf.WriteString("\n\tp0 = adjustSrcPosForAddressRepeat(p0)\n\tp1 = adjustSrcPosForAddressRepeat(p1)\n")
		}
		buf.WriteString("\n\n")

		if address == AddressUnsafe {
			buf.WriteString("\n\tc0 := imageSrc0UnsafeAt(p0)\n\tc1 := imageSrc0UnsafeAt(vec2(p1.x, p0.y))\n\tc2 := imageSrc0UnsafeAt(vec2(p0.x, p1.y))\n\tc3 := imageSrc0UnsafeAt(p1)\n")
		} else {
			buf.WriteString("\n\tc0 := imageSrc0At(p0)\n\tc1 := imageSrc0At(vec2(p1.x, p0.y))\n\tc2 := imageSrc0At(vec2(p0.x, p1.y))\n\tc3 := imageSrc0At(p1)\n")
		}
		buf.WriteString("\n\n")

		switch filter {
		case FilterLinear:
			buf.WriteString("\n\trate := fract(p1)\n")
		case FilterPixelated:
			buf.WriteString("\n\trate := clamp(fract(p1)/inversedScale, 0, 1)\n")
		}
		buf.WriteString("\n\tclr := mix(mix(c0, c1, rate.x), mix(c2, c3, rate.x), rate.y)\n")
	}
	buf.WriteString("\n\n")

	if useColorM {
		buf.WriteString("\n\t// Un-premultiply alpha.\n\t// When the alpha is 0, 1-sign(alpha) is 1.0, which means division does nothing.\n\tclr.rgb /= clr.a + (1-sign(clr.a))\n\t// Apply the clr matrix.\n\tclr = (ColorMBody * clr) + ColorMTranslation\n\t// Premultiply alpha\n\tclr.rgb *= clr.a\n\t// Apply the color scale.\n\tclr *= color\n\t// Clamp the output.\n\tclr.rgb = min(clr.rgb, clr.a)\n")
	} else {
		buf.WriteString("\n\t// Apply the color scale.\n\tclr *= color\n")
	}
	buf.WriteString("\n\n\treturn clr\n}\n\n")
}

// ShaderSource returns the built-in shader source based on the given parameters.
//
// The returned shader always uses a color matrix so far.
func ShaderSource(filter Filter, address Address, useColorM bool) []byte {
	shadersM.Lock()
	defer shadersM.Unlock()

	var c int
	if useColorM {
		c = 1
	}
	if s := shaders[filter][address][c]; s != nil {
		return s
	}

	var buf bytes.Buffer
	buildShaderSource(&buf, filter, address, useColorM)

	b := buf.Bytes()
	shaders[filter][address][c] = b
	return b
}

//ebitengine:shadersource
const ClearShaderSource = `//kage:unit pixels

package main

func Fragment() vec4 {
	return vec4(0)
}
`
