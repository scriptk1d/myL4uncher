//go:build !amd64 && !arm64

package screencap

import "image"

// GPUInfo reports hardware WebGPU compute availability on non-amd64/arm64 targets.
func GPUInfo() GPUComputeInfo {
	return GPUComputeInfo{}
}

// ReleaseIdleGPUBuffers is a no-op on targets without WebGPU compute.
func ReleaseIdleGPUBuffers() {}

func gpuBoxBlurNRGBA(_ *image.NRGBA, _, _ int) (*image.NRGBA, bool) {
	return nil, false
}

func gpuMosaicNRGBA(_ *image.NRGBA, _, _, _ int) (*image.NRGBA, bool) {
	return nil, false
}

func gpuGrayscaleNRGBAPix(_ []byte) bool {
	return false
}

func gpuInvertNRGBAPix(_ []byte) bool {
	return false
}
