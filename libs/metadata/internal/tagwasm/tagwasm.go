package tagwasm

import (
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

//go:embed tags.wasm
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
		return nil, fmt.Errorf("tagwasm: compile module: %w", err)
	}
	return &engine{runtime: rt, compiled: compiled}, nil
})

var defaultPool = &pool{}

type pool struct {
	mu   sync.Mutex
	free []*instance
}

type instance struct {
	mod       api.Module
	fnAlloc   api.Function
	fnDealloc api.Function
	fnRead    api.Function
	fnPicture api.Function
	fnWrite   api.Function
}

func (p *pool) acquire(ctx context.Context) (*instance, error) {
	p.mu.Lock()
	if n := len(p.free); n > 0 {
		inst := p.free[n-1]
		p.free = p.free[:n-1]
		p.mu.Unlock()
		return inst, nil
	}
	p.mu.Unlock()

	eng, err := getEngine()
	if err != nil {
		return nil, err
	}
	mod, err := eng.runtime.InstantiateModule(ctx, eng.compiled, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, fmt.Errorf("tagwasm: instantiate: %w", err)
	}
	return &instance{
		mod:       mod,
		fnAlloc:   mod.ExportedFunction("tag_alloc"),
		fnDealloc: mod.ExportedFunction("tag_dealloc"),
		fnRead:    mod.ExportedFunction("tag_read"),
		fnPicture: mod.ExportedFunction("tag_extract_picture"),
		fnWrite:   mod.ExportedFunction("tag_write"),
	}, nil
}

func (p *pool) release(inst *instance) {
	if inst == nil {
		return
	}
	p.mu.Lock()
	p.free = append(p.free, inst)
	p.mu.Unlock()
}

func (inst *instance) allocWrite(ctx context.Context, data []byte) (uint32, uint32, error) {
	size := uint32(max(len(data), 1))
	res, err := inst.fnAlloc.Call(ctx, uint64(size))
	if err != nil {
		return 0, 0, err
	}
	ptr := uint32(res[0])
	if ptr == 0 {
		return 0, 0, errors.New("tagwasm: alloc failed")
	}
	if len(data) > 0 && !inst.mod.Memory().Write(ptr, data) {
		_, _ = inst.fnDealloc.Call(ctx, uint64(ptr), uint64(size))
		return 0, 0, errors.New("tagwasm: memory write failed")
	}
	return ptr, size, nil
}

func (inst *instance) dealloc(ctx context.Context, ptr, size uint32) {
	if ptr == 0 {
		return
	}
	_, _ = inst.fnDealloc.Call(ctx, uint64(ptr), uint64(max(size, 1)))
}

func (inst *instance) readOwnedBytes(ctx context.Context, ptr, length uint32) ([]byte, error) {
	if ptr == 0 || length == 0 {
		return nil, nil
	}
	defer inst.dealloc(ctx, ptr, length)
	raw, ok := inst.mod.Memory().Read(ptr, length)
	if !ok {
		return nil, errors.New("tagwasm: memory read failed")
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	return out, nil
}

// ReadTagsJSON parses tags from data (with optional file extension hint) and
// returns the raw JSON payload from lofty.
func ReadTagsJSON(ctx context.Context, data []byte, ext string) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("tagwasm: empty input")
	}
	inst, err := defaultPool.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer defaultPool.release(inst)

	bufPtr, bufCap, err := inst.allocWrite(ctx, data)
	if err != nil {
		return nil, err
	}
	defer inst.dealloc(ctx, bufPtr, bufCap)

	extPtr, extCap, err := inst.allocWrite(ctx, []byte(ext))
	if err != nil {
		return nil, err
	}
	defer inst.dealloc(ctx, extPtr, extCap)

	outMetaPtr, outMetaCap, err := inst.allocWrite(ctx, make([]byte, 8))
	if err != nil {
		return nil, err
	}
	defer inst.dealloc(ctx, outMetaPtr, outMetaCap)

	rc, err := inst.fnRead.Call(
		ctx,
		uint64(bufPtr), uint64(len(data)),
		uint64(extPtr), uint64(len(ext)),
		uint64(outMetaPtr), uint64(outMetaPtr+4),
	)
	if err != nil {
		return nil, err
	}
	if code := int32(rc[0]); code != 0 {
		return nil, fmt.Errorf("tagwasm: read failed (%d)", code)
	}
	meta, ok := inst.mod.Memory().Read(outMetaPtr, 8)
	if !ok {
		return nil, errors.New("tagwasm: read output pointers failed")
	}
	outPtr := binary.LittleEndian.Uint32(meta[0:4])
	outLen := binary.LittleEndian.Uint32(meta[4:8])
	return inst.readOwnedBytes(ctx, outPtr, outLen)
}

// ExtractPicture extracts embedded cover art bytes and MIME type if present.
func ExtractPicture(ctx context.Context, data []byte, ext string) ([]byte, string, bool, error) {
	if len(data) == 0 {
		return nil, "", false, nil
	}
	inst, err := defaultPool.acquire(ctx)
	if err != nil {
		return nil, "", false, err
	}
	defer defaultPool.release(inst)

	bufPtr, bufCap, err := inst.allocWrite(ctx, data)
	if err != nil {
		return nil, "", false, err
	}
	defer inst.dealloc(ctx, bufPtr, bufCap)

	extPtr, extCap, err := inst.allocWrite(ctx, []byte(ext))
	if err != nil {
		return nil, "", false, err
	}
	defer inst.dealloc(ctx, extPtr, extCap)

	outMetaPtr, outMetaCap, err := inst.allocWrite(ctx, make([]byte, 16))
	if err != nil {
		return nil, "", false, err
	}
	defer inst.dealloc(ctx, outMetaPtr, outMetaCap)

	rc, err := inst.fnPicture.Call(
		ctx,
		uint64(bufPtr), uint64(len(data)),
		uint64(extPtr), uint64(len(ext)),
		uint64(outMetaPtr), uint64(outMetaPtr+4),
		uint64(outMetaPtr+8), uint64(outMetaPtr+12),
	)
	if err != nil {
		return nil, "", false, err
	}
	code := int32(rc[0])
	if code == 0 {
		return nil, "", false, nil
	}
	if code < 0 {
		return nil, "", false, fmt.Errorf("tagwasm: extract picture failed (%d)", code)
	}
	meta, ok := inst.mod.Memory().Read(outMetaPtr, 16)
	if !ok {
		return nil, "", false, errors.New("tagwasm: read picture pointers failed")
	}
	picPtr := binary.LittleEndian.Uint32(meta[0:4])
	picLen := binary.LittleEndian.Uint32(meta[4:8])
	mimePtr := binary.LittleEndian.Uint32(meta[8:12])
	mimeLen := binary.LittleEndian.Uint32(meta[12:16])

	picBytes, err := inst.readOwnedBytes(ctx, picPtr, picLen)
	if err != nil {
		inst.dealloc(ctx, mimePtr, mimeLen)
		return nil, "", false, err
	}
	mimeBytes, err := inst.readOwnedBytes(ctx, mimePtr, mimeLen)
	if err != nil {
		return nil, "", false, err
	}
	return picBytes, string(mimeBytes), true, nil
}

// WriteTags applies a JSON patch to data and returns the updated audio bytes.
func WriteTags(ctx context.Context, data []byte, ext string, patchJSON []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("tagwasm: empty input")
	}
	inst, err := defaultPool.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer defaultPool.release(inst)

	bufPtr, bufCap, err := inst.allocWrite(ctx, data)
	if err != nil {
		return nil, err
	}
	defer inst.dealloc(ctx, bufPtr, bufCap)

	extPtr, extCap, err := inst.allocWrite(ctx, []byte(ext))
	if err != nil {
		return nil, err
	}
	defer inst.dealloc(ctx, extPtr, extCap)

	patchPtr, patchCap, err := inst.allocWrite(ctx, patchJSON)
	if err != nil {
		return nil, err
	}
	defer inst.dealloc(ctx, patchPtr, patchCap)

	outMetaPtr, outMetaCap, err := inst.allocWrite(ctx, make([]byte, 8))
	if err != nil {
		return nil, err
	}
	defer inst.dealloc(ctx, outMetaPtr, outMetaCap)

	rc, err := inst.fnWrite.Call(
		ctx,
		uint64(bufPtr), uint64(len(data)),
		uint64(extPtr), uint64(len(ext)),
		uint64(patchPtr), uint64(len(patchJSON)),
		uint64(outMetaPtr), uint64(outMetaPtr+4),
	)
	if err != nil {
		return nil, err
	}
	if code := int32(rc[0]); code != 0 {
		return nil, fmt.Errorf("tagwasm: write failed (%d)", code)
	}
	meta, ok := inst.mod.Memory().Read(outMetaPtr, 8)
	if !ok {
		return nil, errors.New("tagwasm: read write output pointers failed")
	}
	outPtr := binary.LittleEndian.Uint32(meta[0:4])
	outLen := binary.LittleEndian.Uint32(meta[4:8])
	return inst.readOwnedBytes(ctx, outPtr, outLen)
}
