//go:build amd64 || arm64

package screencap

import (
	"context"
	"encoding/binary"
	"image"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

const (
	// Pixel thresholds above which hardware WebGPU compute outpaces SIMD CPU even with PCIe transfer.
	gpuBlurMinPixels   = 24576  // ~160x160+
	gpuMosaicMinPixels = 65536  // ~256x256+
	gpuFilterMinPixels = 262144 // ~512x512+
	gpuUniformSize     = 32
	gpuReadbackTimeout = 3 * time.Second
)

type wgpuComputePipeline struct {
	shader   *wgpu.ShaderModule
	bgl      *wgpu.BindGroupLayout
	plLayout *wgpu.PipelineLayout
	pipeline *wgpu.ComputePipeline
}

func (p *wgpuComputePipeline) release() {
	if p == nil {
		return
	}
	if p.pipeline != nil {
		p.pipeline.Release()
	}
	if p.plLayout != nil {
		p.plLayout.Release()
	}
	if p.bgl != nil {
		p.bgl.Release()
	}
	if p.shader != nil {
		p.shader.Release()
	}
}

type wgpuComputeEngine struct {
	mu       sync.Mutex
	inited   bool
	disabled bool
	info     GPUComputeInfo

	instance *wgpu.Instance
	adapter  *wgpu.Adapter
	device   *wgpu.Device

	blurPipe   *wgpuComputePipeline
	mosaicPipe *wgpuComputePipeline
	grayPipe   *wgpuComputePipeline
	invertPipe *wgpuComputePipeline

	// Reusable VRAM buffers grown on demand and released automatically after idle to keep RSS low.
	bufCap       uint64
	bufA         *wgpu.Buffer
	bufB         *wgpu.Buffer
	staging      *wgpu.Buffer
	uniformBufH  *wgpu.Buffer
	uniformBufV  *wgpu.Buffer
	idleBufTimer *time.Timer
}

var globalGPU wgpuComputeEngine

// ReleaseIdleGPUBuffers releases all transient VRAM/staging buffers AND tears down the idle
// WebGPU/Vulkan logical device, compiled pipelines, adapter, and instance so Mesa/NVIDIA/DX12
// driver memory (~120-200 MiB RSS) is returned to the OS when screenshot/filter editing is idle.
// The engine transparently re-initializes on the next GPU filter dispatch.
func ReleaseIdleGPUBuffers() {
	globalGPU.mu.Lock()
	globalGPU.releaseAllLocked()
	globalGPU.mu.Unlock()
}

func (e *wgpuComputeEngine) releaseBuffersLocked() {
	if e.idleBufTimer != nil {
		e.idleBufTimer.Stop()
		e.idleBufTimer = nil
	}
	if e.bufA != nil {
		e.bufA.Release()
		e.bufA = nil
	}
	if e.bufB != nil {
		e.bufB.Release()
		e.bufB = nil
	}
	if e.staging != nil {
		e.staging.Release()
		e.staging = nil
	}
	e.bufCap = 0
}

func (e *wgpuComputeEngine) releaseAllLocked() {
	e.releaseBuffersLocked()
	if e.blurPipe != nil {
		e.blurPipe.release()
		e.blurPipe = nil
	}
	if e.mosaicPipe != nil {
		e.mosaicPipe.release()
		e.mosaicPipe = nil
	}
	if e.grayPipe != nil {
		e.grayPipe.release()
		e.grayPipe = nil
	}
	if e.invertPipe != nil {
		e.invertPipe.release()
		e.invertPipe = nil
	}
	if e.uniformBufH != nil {
		e.uniformBufH.Release()
		e.uniformBufH = nil
	}
	if e.uniformBufV != nil {
		e.uniformBufV.Release()
		e.uniformBufV = nil
	}
	if e.device != nil {
		e.device.Release()
		e.device = nil
	}
	if e.adapter != nil {
		e.adapter.Release()
		e.adapter = nil
	}
	if e.instance != nil {
		e.instance.Release()
		e.instance = nil
	}
	// Reset inited so the next GPU dispatch can recreate the device on demand (preserve explicit disabled state).
	if !e.disabled {
		e.inited = false
	}
}

func (e *wgpuComputeEngine) scheduleBufferReleaseLocked() {
	const idleTTL = 6 * time.Second
	if e.idleBufTimer != nil {
		e.idleBufTimer.Reset(idleTTL)
		return
	}
	e.idleBufTimer = time.AfterFunc(idleTTL, func() {
		globalGPU.mu.Lock()
		globalGPU.releaseAllLocked()
		globalGPU.mu.Unlock()
	})
}

// GPUInfo reports whether a real hardware GPU (Vulkan/Metal/DX12) is active via gogpu/wgpu.
func GPUInfo() GPUComputeInfo {
	globalGPU.mu.Lock()
	defer globalGPU.mu.Unlock()
	globalGPU.ensureInitLocked()
	return globalGPU.info
}

func isSoftwareAdapterName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, kw := range []string{"llvmpipe", "lavapipe", "swiftshader", "softpipe", "software", "microsoft basic render"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func (e *wgpuComputeEngine) ensureInitLocked() bool {
	if e.inited {
		return !e.disabled && e.device != nil
	}
	e.inited = true

	env := strings.ToLower(strings.TrimSpace(os.Getenv("MYL4UNCHER_GPU")))
	if env == "0" || env == "off" || env == "false" || env == "cpu" {
		e.disabled = true
		return false
	}

	ok := false
	func() {
		defer func() {
			if recover() != nil {
				e.disabled = true
				ok = false
			}
		}()

		inst, err := wgpu.CreateInstance(&wgpu.InstanceDescriptor{
			Backends: gputypes.BackendsPrimary,
		})
		if err != nil || inst == nil {
			e.disabled = true
			return
		}
		adapter, err := inst.RequestAdapter(&wgpu.RequestAdapterOptions{
			PowerPreference: gputypes.PowerPreferenceHighPerformance,
		})
		if err != nil || adapter == nil {
			inst.Release()
			e.disabled = true
			return
		}
		ai := adapter.Info()
		if ai.DeviceType == gputypes.DeviceTypeCPU ||
			ai.Backend == gputypes.BackendEmpty ||
			ai.Backend == gputypes.BackendSoftware ||
			isSoftwareAdapterName(ai.Name) {
			adapter.Release()
			inst.Release()
			e.disabled = true
			return
		}
		dev, err := adapter.RequestDevice(nil)
		if err != nil || dev == nil {
			adapter.Release()
			inst.Release()
			e.disabled = true
			return
		}
		uH, err := dev.CreateBuffer(&wgpu.BufferDescriptor{
			Label: "screencap-uniform-h",
			Size:  gpuUniformSize,
			Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst,
		})
		if err != nil {
			dev.Release()
			adapter.Release()
			inst.Release()
			e.disabled = true
			return
		}
		uV, err := dev.CreateBuffer(&wgpu.BufferDescriptor{
			Label: "screencap-uniform-v",
			Size:  gpuUniformSize,
			Usage: wgpu.BufferUsageUniform | wgpu.BufferUsageCopyDst,
		})
		if err != nil {
			uH.Release()
			dev.Release()
			adapter.Release()
			inst.Release()
			e.disabled = true
			return
		}

		e.instance = inst
		e.adapter = adapter
		e.device = dev
		e.uniformBufH = uH
		e.uniformBufV = uV
		e.info = GPUComputeInfo{
			Available:   true,
			Backend:     ai.Backend.String(),
			AdapterName: ai.Name,
			DeviceType:  ai.DeviceType.String(),
		}
		ok = true
	}()
	return ok
}

func (e *wgpuComputeEngine) compilePipelineLocked(label, wgsl string) (*wgpuComputePipeline, error) {
	shader, err := e.device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{
		Label: label + "-shader",
		WGSL:  wgsl,
	})
	if err != nil {
		return nil, err
	}
	bgl, err := e.device.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{
		Label: label + "-bgl",
		Entries: []gputypes.BindGroupLayoutEntry{
			{Binding: 0, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
			{Binding: 1, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
			{Binding: 2, Visibility: wgpu.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeUniform}},
		},
	})
	if err != nil {
		shader.Release()
		return nil, err
	}
	plLayout, err := e.device.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{
		Label:            label + "-pl",
		BindGroupLayouts: []*wgpu.BindGroupLayout{bgl},
	})
	if err != nil {
		bgl.Release()
		shader.Release()
		return nil, err
	}
	pipe, err := e.device.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{
		Label:      label + "-pipe",
		Layout:     plLayout,
		Module:     shader,
		EntryPoint: "main",
	})
	if err != nil {
		plLayout.Release()
		bgl.Release()
		shader.Release()
		return nil, err
	}
	return &wgpuComputePipeline{
		shader:   shader,
		bgl:      bgl,
		plLayout: plLayout,
		pipeline: pipe,
	}, nil
}

func (e *wgpuComputeEngine) ensureBuffersLocked(byteSize uint64) error {
	if byteSize < 4 {
		byteSize = 4
	}
	// Align to 4 bytes (WebGPU WriteBuffer requirement).
	byteSize = (byteSize + 3) &^ 3
	e.scheduleBufferReleaseLocked()
	if e.bufCap >= byteSize && e.bufA != nil && e.bufB != nil && e.staging != nil {
		return nil
	}
	// Avoid 2x over-allocation on multi-megabyte buffers to keep mapped host staging RAM tight.
	newCap := byteSize
	if byteSize < 4<<20 && e.bufCap > 0 && newCap < e.bufCap*2 {
		newCap = min(uint64(4<<20), e.bufCap*2)
	}
	a, err := e.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "screencap-buf-a",
		Size:  newCap,
		Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst | wgpu.BufferUsageCopySrc,
	})
	if err != nil {
		return err
	}
	b, err := e.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "screencap-buf-b",
		Size:  newCap,
		Usage: wgpu.BufferUsageStorage | wgpu.BufferUsageCopyDst | wgpu.BufferUsageCopySrc,
	})
	if err != nil {
		a.Release()
		return err
	}
	st, err := e.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "screencap-staging",
		Size:  newCap,
		Usage: wgpu.BufferUsageCopyDst | wgpu.BufferUsageMapRead,
	})
	if err != nil {
		a.Release()
		b.Release()
		return err
	}
	if e.bufA != nil {
		e.bufA.Release()
	}
	if e.bufB != nil {
		e.bufB.Release()
	}
	if e.staging != nil {
		e.staging.Release()
	}
	e.bufA = a
	e.bufB = b
	e.staging = st
	e.bufCap = newCap
	return nil
}

func (e *wgpuComputeEngine) readbackLocked(dst []byte) error {
	byteSize := uint64(len(dst))
	ctx, cancel := context.WithTimeout(context.Background(), gpuReadbackTimeout)
	defer cancel()
	if err := e.staging.Map(ctx, wgpu.MapModeRead, 0, byteSize); err != nil {
		return err
	}
	rng, err := e.staging.MappedRange(0, byteSize)
	if err != nil {
		_ = e.staging.Unmap()
		return err
	}
	copy(dst, rng.Bytes()[:len(dst)])
	return e.staging.Unmap()
}

func tightNRGBAPix(src *image.NRGBA) ([]byte, int, int) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0
	}
	if b.Min.X == 0 && b.Min.Y == 0 && src.Stride == w*4 && len(src.Pix) >= w*h*4 {
		return src.Pix[:w*h*4], w, h
	}
	packed := make([]byte, w*h*4)
	rowBytes := w * 4
	for y := 0; y < h; y++ {
		sOff := src.PixOffset(b.Min.X, b.Min.Y+y)
		copy(packed[y*rowBytes:(y+1)*rowBytes], src.Pix[sOff:sOff+rowBytes])
	}
	return packed, w, h
}

// gpuBoxBlurNRGBA runs separable box blur (passes iterations of H+V) purely in GPU VRAM via gogpu/wgpu.
// Returns (nil, false) whenever no hardware GPU is available or input is below the GPU dispatch threshold.
func gpuBoxBlurNRGBA(src *image.NRGBA, radius, passes int) (*image.NRGBA, bool) {
	if src == nil || radius <= 0 || passes <= 0 {
		return nil, false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w*h < gpuBlurMinPixels {
		return nil, false
	}

	globalGPU.mu.Lock()
	defer globalGPU.mu.Unlock()
	if !globalGPU.ensureInitLocked() {
		return nil, false
	}

	var result *image.NRGBA
	ok := false
	func() {
		defer func() {
			if recover() != nil {
				globalGPU.disabled = true
				ok = false
			}
		}()

		if globalGPU.blurPipe == nil {
			pipe, err := globalGPU.compilePipelineLocked("box-blur", wgslBoxBlurPass)
			if err != nil {
				globalGPU.disabled = true
				return
			}
			globalGPU.blurPipe = pipe
		}

		inPix, pw, ph := tightNRGBAPix(src)
		byteSize := uint64(len(inPix))
		if err := globalGPU.ensureBuffersLocked(byteSize); err != nil {
			return
		}
		if err := globalGPU.device.Queue().WriteBuffer(globalGPU.bufA, 0, inPix); err != nil {
			return
		}

		var uH, uV [gpuUniformSize]byte
		binary.LittleEndian.PutUint32(uH[0:4], uint32(pw))
		binary.LittleEndian.PutUint32(uH[4:8], uint32(ph))
		binary.LittleEndian.PutUint32(uH[8:12], uint32(radius))
		binary.LittleEndian.PutUint32(uH[12:16], 0) // Horizontal pass
		binary.LittleEndian.PutUint32(uV[0:4], uint32(pw))
		binary.LittleEndian.PutUint32(uV[4:8], uint32(ph))
		binary.LittleEndian.PutUint32(uV[8:12], uint32(radius))
		binary.LittleEndian.PutUint32(uV[12:16], 1) // Vertical pass

		if err := globalGPU.device.Queue().WriteBuffer(globalGPU.uniformBufH, 0, uH[:]); err != nil {
			return
		}
		if err := globalGPU.device.Queue().WriteBuffer(globalGPU.uniformBufV, 0, uV[:]); err != nil {
			return
		}

		bgH, err := globalGPU.device.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label:  "blur-bg-h",
			Layout: globalGPU.blurPipe.bgl,
			Entries: []wgpu.BindGroupEntry{
				{Binding: 0, Buffer: globalGPU.bufA, Size: byteSize},
				{Binding: 1, Buffer: globalGPU.bufB, Size: byteSize},
				{Binding: 2, Buffer: globalGPU.uniformBufH, Size: gpuUniformSize},
			},
		})
		if err != nil {
			return
		}
		defer bgH.Release()

		bgV, err := globalGPU.device.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label:  "blur-bg-v",
			Layout: globalGPU.blurPipe.bgl,
			Entries: []wgpu.BindGroupEntry{
				{Binding: 0, Buffer: globalGPU.bufB, Size: byteSize},
				{Binding: 1, Buffer: globalGPU.bufA, Size: byteSize},
				{Binding: 2, Buffer: globalGPU.uniformBufV, Size: gpuUniformSize},
			},
		})
		if err != nil {
			return
		}
		defer bgV.Release()

		enc, err := globalGPU.device.CreateCommandEncoder(nil)
		if err != nil {
			return
		}
		wgX := uint32((pw + 15) / 16)
		wgY := uint32((ph + 15) / 16)
		for i := 0; i < passes; i++ {
			pH, err := enc.BeginComputePass(nil)
			if err != nil {
				return
			}
			pH.SetPipeline(globalGPU.blurPipe.pipeline)
			pH.SetBindGroup(0, bgH, nil)
			pH.Dispatch(wgX, wgY, 1)
			if err := pH.End(); err != nil {
				return
			}

			pV, err := enc.BeginComputePass(nil)
			if err != nil {
				return
			}
			pV.SetPipeline(globalGPU.blurPipe.pipeline)
			pV.SetBindGroup(0, bgV, nil)
			pV.Dispatch(wgX, wgY, 1)
			if err := pV.End(); err != nil {
				return
			}
		}
		enc.CopyBufferToBuffer(globalGPU.bufA, 0, globalGPU.staging, 0, byteSize)
		cmdBuf, err := enc.Finish()
		if err != nil {
			return
		}
		if _, err := globalGPU.device.Queue().Submit(cmdBuf); err != nil {
			return
		}

		out := image.NewNRGBA(image.Rect(0, 0, pw, ph))
		if err := globalGPU.readbackLocked(out.Pix); err != nil {
			return
		}
		result = out
		ok = true
	}()
	return result, ok
}

// gpuMosaicNRGBA computes block-averaged mosaic on hardware GPU via gogpu/wgpu.
// gridStartX/gridStartY are the aligned grid origins relative to src's (0,0) pixel coordinates.
func gpuMosaicNRGBA(src *image.NRGBA, blockSize, gridStartX, gridStartY int) (*image.NRGBA, bool) {
	if src == nil || blockSize < 2 {
		return nil, false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w*h < gpuMosaicMinPixels {
		return nil, false
	}

	globalGPU.mu.Lock()
	defer globalGPU.mu.Unlock()
	if !globalGPU.ensureInitLocked() {
		return nil, false
	}

	var result *image.NRGBA
	ok := false
	func() {
		defer func() {
			if recover() != nil {
				globalGPU.disabled = true
				ok = false
			}
		}()

		if globalGPU.mosaicPipe == nil {
			pipe, err := globalGPU.compilePipelineLocked("mosaic", wgslMosaic)
			if err != nil {
				globalGPU.disabled = true
				return
			}
			globalGPU.mosaicPipe = pipe
		}

		inPix, pw, ph := tightNRGBAPix(src)
		byteSize := uint64(len(inPix))
		if err := globalGPU.ensureBuffersLocked(byteSize); err != nil {
			return
		}
		if err := globalGPU.device.Queue().WriteBuffer(globalGPU.bufA, 0, inPix); err != nil {
			return
		}

		blocksX := (pw - gridStartX + blockSize - 1) / blockSize
		blocksY := (ph - gridStartY + blockSize - 1) / blockSize
		if blocksX <= 0 || blocksY <= 0 {
			return
		}

		var u [gpuUniformSize]byte
		binary.LittleEndian.PutUint32(u[0:4], uint32(pw))
		binary.LittleEndian.PutUint32(u[4:8], uint32(ph))
		binary.LittleEndian.PutUint32(u[8:12], uint32(blockSize))
		binary.LittleEndian.PutUint32(u[12:16], uint32(int32(gridStartX)))
		binary.LittleEndian.PutUint32(u[16:20], uint32(int32(gridStartY)))
		binary.LittleEndian.PutUint32(u[20:24], uint32(blocksX))
		binary.LittleEndian.PutUint32(u[24:28], uint32(blocksY))
		binary.LittleEndian.PutUint32(u[28:32], 0)

		if err := globalGPU.device.Queue().WriteBuffer(globalGPU.uniformBufH, 0, u[:]); err != nil {
			return
		}

		bg, err := globalGPU.device.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label:  "mosaic-bg",
			Layout: globalGPU.mosaicPipe.bgl,
			Entries: []wgpu.BindGroupEntry{
				{Binding: 0, Buffer: globalGPU.bufA, Size: byteSize},
				{Binding: 1, Buffer: globalGPU.bufB, Size: byteSize},
				{Binding: 2, Buffer: globalGPU.uniformBufH, Size: gpuUniformSize},
			},
		})
		if err != nil {
			return
		}
		defer bg.Release()

		enc, err := globalGPU.device.CreateCommandEncoder(nil)
		if err != nil {
			return
		}
		pass, err := enc.BeginComputePass(nil)
		if err != nil {
			return
		}
		pass.SetPipeline(globalGPU.mosaicPipe.pipeline)
		pass.SetBindGroup(0, bg, nil)
		pass.Dispatch(uint32((blocksX+7)/8), uint32((blocksY+7)/8), 1)
		if err := pass.End(); err != nil {
			return
		}
		enc.CopyBufferToBuffer(globalGPU.bufB, 0, globalGPU.staging, 0, byteSize)
		cmdBuf, err := enc.Finish()
		if err != nil {
			return
		}
		if _, err := globalGPU.device.Queue().Submit(cmdBuf); err != nil {
			return
		}

		out := image.NewNRGBA(image.Rect(0, 0, pw, ph))
		if err := globalGPU.readbackLocked(out.Pix); err != nil {
			return
		}
		result = out
		ok = true
	}()
	return result, ok
}

func gpuPixelFilter1D(pix []byte, label, wgsl string, pipeSlot **wgpuComputePipeline) bool {
	nPixels := len(pix) / 4
	if nPixels < gpuFilterMinPixels {
		return false
	}

	globalGPU.mu.Lock()
	defer globalGPU.mu.Unlock()
	if !globalGPU.ensureInitLocked() {
		return false
	}

	ok := false
	func() {
		defer func() {
			if recover() != nil {
				globalGPU.disabled = true
				ok = false
			}
		}()

		if *pipeSlot == nil {
			pipe, err := globalGPU.compilePipelineLocked(label, wgsl)
			if err != nil {
				globalGPU.disabled = true
				return
			}
			*pipeSlot = pipe
		}

		byteSize := uint64(nPixels * 4)
		if err := globalGPU.ensureBuffersLocked(byteSize); err != nil {
			return
		}
		if err := globalGPU.device.Queue().WriteBuffer(globalGPU.bufA, 0, pix[:byteSize]); err != nil {
			return
		}
		var u [gpuUniformSize]byte
		binary.LittleEndian.PutUint32(u[0:4], uint32(nPixels))
		if err := globalGPU.device.Queue().WriteBuffer(globalGPU.uniformBufH, 0, u[:]); err != nil {
			return
		}

		bg, err := globalGPU.device.CreateBindGroup(&wgpu.BindGroupDescriptor{
			Label:  label + "-bg",
			Layout: (*pipeSlot).bgl,
			Entries: []wgpu.BindGroupEntry{
				{Binding: 0, Buffer: globalGPU.bufA, Size: byteSize},
				{Binding: 1, Buffer: globalGPU.bufB, Size: byteSize},
				{Binding: 2, Buffer: globalGPU.uniformBufH, Size: gpuUniformSize},
			},
		})
		if err != nil {
			return
		}
		defer bg.Release()

		enc, err := globalGPU.device.CreateCommandEncoder(nil)
		if err != nil {
			return
		}
		pass, err := enc.BeginComputePass(nil)
		if err != nil {
			return
		}
		pass.SetPipeline((*pipeSlot).pipeline)
		pass.SetBindGroup(0, bg, nil)
		pass.Dispatch(uint32((nPixels+255)/256), 1, 1)
		if err := pass.End(); err != nil {
			return
		}
		enc.CopyBufferToBuffer(globalGPU.bufB, 0, globalGPU.staging, 0, byteSize)
		cmdBuf, err := enc.Finish()
		if err != nil {
			return
		}
		if _, err := globalGPU.device.Queue().Submit(cmdBuf); err != nil {
			return
		}
		if err := globalGPU.readbackLocked(pix[:byteSize]); err != nil {
			return
		}
		ok = true
	}()
	return ok
}

func gpuGrayscaleNRGBAPix(pix []byte) bool {
	return gpuPixelFilter1D(pix, "grayscale", wgslGrayscale, &globalGPU.grayPipe)
}

func gpuInvertNRGBAPix(pix []byte) bool {
	return gpuPixelFilter1D(pix, "invert", wgslInvert, &globalGPU.invertPipe)
}
