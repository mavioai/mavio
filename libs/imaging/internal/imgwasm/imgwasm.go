package imgwasm

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

//go:embed imgdsp.wasm
var wasmBytes []byte

type engine struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
}

var getEngine = sync.OnceValues(func() (*engine, error) {
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("imgwasm: compile module: %w", err)
	}
	return &engine{runtime: rt, compiled: compiled}, nil
})

var pool = &instancePool{}

type instancePool struct {
	mu   sync.Mutex
	free []*instance
}

func (p *instancePool) acquire(ctx context.Context) (*instance, error) {
	p.mu.Lock()
	if n := len(p.free); n > 0 {
		inst := p.free[n-1]
		p.free = p.free[:n-1]
		p.mu.Unlock()
		return inst, nil
	}
	p.mu.Unlock()
	return newInstance(ctx)
}

func (p *instancePool) release(inst *instance) {
	if inst == nil {
		return
	}
	p.mu.Lock()
	p.free = append(p.free, inst)
	p.mu.Unlock()
}

type wasmBuf struct {
	ptr uint32
	cap uint32
}

type instance struct {
	mod       api.Module
	fnAlloc   api.Function
	fnDealloc api.Function
	fnResize  api.Function
	fnSharpen api.Function
	fnPalette api.Function

	bufSrc wasmBuf
	bufDst wasmBuf
}

func newInstance(ctx context.Context) (*instance, error) {
	eng, err := getEngine()
	if err != nil {
		return nil, err
	}
	mod, err := eng.runtime.InstantiateModule(ctx, eng.compiled, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, fmt.Errorf("imgwasm: instantiate: %w", err)
	}
	return &instance{
		mod:       mod,
		fnAlloc:   mod.ExportedFunction("img_alloc"),
		fnDealloc: mod.ExportedFunction("img_dealloc"),
		fnResize:  mod.ExportedFunction("img_resize_rgba"),
		fnSharpen: mod.ExportedFunction("img_sharpen_rgba"),
		fnPalette: mod.ExportedFunction("img_extract_palette"),
	}, nil
}

func (inst *instance) ensure(ctx context.Context, b *wasmBuf, need uint32) (uint32, error) {
	if need == 0 {
		return 0, nil
	}
	if b.cap >= need {
		return b.ptr, nil
	}
	if b.cap > 0 {
		if _, err := inst.fnDealloc.Call(ctx, uint64(b.ptr), uint64(b.cap)); err != nil {
			return 0, err
		}
		b.ptr, b.cap = 0, 0
	}
	allocSize := max(need, 4096)
	res, err := inst.fnAlloc.Call(ctx, uint64(allocSize))
	if err != nil {
		return 0, err
	}
	ptr := uint32(res[0])
	if ptr == 0 {
		return 0, errors.New("imgwasm: allocation failed")
	}
	b.ptr, b.cap = ptr, allocSize
	return ptr, nil
}

// ResizeRGBA scales an RGBA8 pixel slice of size srcW×srcH into dstPix of size
// dstW×dstH. When downscale is true, uses Bilinear interpolation and applies the
// 3×3 sharpening kernel; otherwise uses Catmull–Rom interpolation without sharpening.
func ResizeRGBA(srcPix []byte, srcW, srcH int, dstPix []byte, dstW, dstH int, downscale bool) error {
	ctx := context.Background()
	inst, err := pool.acquire(ctx)
	if err != nil {
		return err
	}
	defer pool.release(inst)

	srcLen := uint32(srcW * srcH * 4)
	dstLen := uint32(dstW * dstH * 4)
	srcPtr, err := inst.ensure(ctx, &inst.bufSrc, srcLen)
	if err != nil {
		return err
	}
	dstPtr, err := inst.ensure(ctx, &inst.bufDst, dstLen)
	if err != nil {
		return err
	}
	mem := inst.mod.Memory()
	if !mem.Write(srcPtr, srcPix[:srcLen]) {
		return errors.New("imgwasm: write source pixels failed")
	}
	var filter, sharpen uint64
	if downscale {
		filter, sharpen = 0, 1
	} else {
		filter, sharpen = 1, 0
	}
	rc, err := inst.fnResize.Call(
		ctx,
		uint64(srcPtr), uint64(srcW), uint64(srcH),
		uint64(dstPtr), uint64(dstW), uint64(dstH),
		filter, sharpen,
	)
	if err != nil {
		return err
	}
	if int32(rc[0]) != 0 {
		return fmt.Errorf("imgwasm: img_resize_rgba failed (%d)", int32(rc[0]))
	}
	out, ok := mem.Read(dstPtr, dstLen)
	if !ok {
		return errors.New("imgwasm: read destination pixels failed")
	}
	copy(dstPix[:dstLen], out)
	return nil
}

// SharpenRGBA applies the light 3×3 sharpening kernel in place on packed RGBA8/NRGBA8 pixels.
func SharpenRGBA(pix []byte, w, h int) error {
	ctx := context.Background()
	inst, err := pool.acquire(ctx)
	if err != nil {
		return err
	}
	defer pool.release(inst)

	pixLen := uint32(w * h * 4)
	ptr, err := inst.ensure(ctx, &inst.bufDst, pixLen)
	if err != nil {
		return err
	}
	mem := inst.mod.Memory()
	if !mem.Write(ptr, pix[:pixLen]) {
		return errors.New("imgwasm: write pixels failed")
	}
	rc, err := inst.fnSharpen.Call(ctx, uint64(ptr), uint64(w), uint64(h))
	if err != nil {
		return err
	}
	if int32(rc[0]) != 0 {
		return fmt.Errorf("imgwasm: img_sharpen_rgba failed (%d)", int32(rc[0]))
	}
	out, ok := mem.Read(ptr, pixLen)
	if !ok {
		return errors.New("imgwasm: read sharpened pixels failed")
	}
	copy(pix[:pixLen], out)
	return nil
}

// ExtractPaletteRGBA extracts six RGB triples (dominant, vibrant, muted,
// dark_surface, light_surface, accent) from RGBA8 pixels.
func ExtractPaletteRGBA(pix []byte, w, h int) ([6][3]uint8, error) {
	var pal [6][3]uint8
	ctx := context.Background()
	inst, err := pool.acquire(ctx)
	if err != nil {
		return pal, err
	}
	defer pool.release(inst)

	pixLen := uint32(w * h * 4)
	srcPtr, err := inst.ensure(ctx, &inst.bufSrc, pixLen)
	if err != nil {
		return pal, err
	}
	dstPtr, err := inst.ensure(ctx, &inst.bufDst, 18)
	if err != nil {
		return pal, err
	}
	mem := inst.mod.Memory()
	if !mem.Write(srcPtr, pix[:pixLen]) {
		return pal, errors.New("imgwasm: write pixels failed")
	}
	rc, err := inst.fnPalette.Call(ctx, uint64(srcPtr), uint64(w), uint64(h), uint64(dstPtr))
	if err != nil {
		return pal, err
	}
	if int32(rc[0]) != 0 {
		return pal, fmt.Errorf("imgwasm: img_extract_palette failed (%d)", int32(rc[0]))
	}
	out, ok := mem.Read(dstPtr, 18)
	if !ok {
		return pal, errors.New("imgwasm: read palette failed")
	}
	for i := range 6 {
		pal[i] = [3]uint8{out[i*3], out[i*3+1], out[i*3+2]}
	}
	return pal, nil
}
