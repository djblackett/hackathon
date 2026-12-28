package main

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

// apiVersion is the oldest ONNX Runtime interface with everything used here.
// The function table only ever grows, so newer libraries work as well.
const apiVersion = 23

// Positions in struct OrtApi of onnxruntime_c_api.h.
const (
	fnGetErrorMessage       = 2
	fnCreateEnv             = 3
	fnDisableTelemetry      = 6
	fnCreateSession         = 7
	fnRun                   = 9
	fnCreateSessionOptions  = 10
	fnSetGraphOptimization  = 23
	fnSetIntraThreads       = 24
	fnInputTypeInfo         = 33
	fnInputName             = 36
	fnCreateTensor          = 49
	fnTensorData            = 51
	fnTypeInfoToTensorInfo  = 55
	fnElementType           = 60
	fnDimensionsCount       = 61
	fnDimensions            = 62
	fnTensorShape           = 65
	fnCreateCPUMemory       = 69
	fnDefaultAllocator      = 78
	fnReleaseStatus         = 93
	fnReleaseSession        = 95
	fnReleaseValue          = 96
	fnReleaseTypeInfo       = 98
	fnReleaseTensorShape    = 99
	fnReleaseSessionOptions = 100
	fnAppendCUDA            = 204
	fnCreateCUDAOptions     = 205
	fnUpdateCUDAOptions     = 206
	fnReleaseCUDAOptions    = 208
	fnTableSize             = 209
)

const (
	typeFloat32 = 1
	typeFloat16 = 10
)

// ort is one loaded ONNX Runtime library.
type ort struct {
	version     string
	fn          *[fnTableSize]uintptr
	env, memory uintptr
	allocator   uintptr
}

// text copies a C string.
func text(p uintptr) string {
	if p == 0 {
		return ""
	}
	at := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	n := 0
	for n < 4096 && *(*byte)(unsafe.Add(at, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(at), n))
}

func cstring(s string) *byte { return unsafe.SliceData(append([]byte(s), 0)) }

func addr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

// call invokes a function that reports an OrtStatus. Go memory named in args
// must be pinned by the caller.
func (o *ort) call(fn int, args ...uintptr) error {
	status, _, _ := purego.SyscallN(o.fn[fn], args...)
	if status == 0 {
		return nil
	}
	message, _, _ := purego.SyscallN(o.fn[fnGetErrorMessage], status)
	err := errors.New(text(message))
	o.release(fnReleaseStatus, status)
	return err
}

func (o *ort) release(fn int, p uintptr) {
	if p != 0 {
		purego.SyscallN(o.fn[fn], p)
	}
}

// out calls a function whose last argument receives a pointer.
func (o *ort) out(fn int, args ...uintptr) (uintptr, error) {
	var pin runtime.Pinner
	defer pin.Unpin()
	p := new(uintptr)
	pin.Pin(p)
	err := o.call(fn, append(args, addr(p))...)
	return *p, err
}

func openRuntime(library string) (*ort, error) {
	handle, err := openLibrary(library)
	if err != nil {
		return nil, fmt.Errorf("cannot load the ONNX Runtime library: %w", err)
	}
	get, err := symbol(handle, "OrtGetApiBase")
	if err != nil {
		return nil, errors.New("the library is not ONNX Runtime")
	}
	base, _, _ := purego.SyscallN(get)
	table := *(**[2]uintptr)(unsafe.Pointer(&base)) // GetApi, GetVersionString
	version, _, _ := purego.SyscallN(table[1])
	o := &ort{version: text(version)}
	api, _, _ := purego.SyscallN(table[0], apiVersion)
	if api == 0 {
		return nil, fmt.Errorf("ONNX Runtime %s is too old, 1.%d or later is needed", o.version, apiVersion)
	}
	o.fn = *(**[fnTableSize]uintptr)(unsafe.Pointer(&api))
	var pin runtime.Pinner
	defer pin.Unpin()
	name := cstring("vision")
	pin.Pin(name)
	const onlyErrors = 3
	if o.env, err = o.out(fnCreateEnv, onlyErrors, addr(name)); err != nil {
		return nil, err
	}
	// Official Windows builds can report usage events. Never allow that.
	if err := o.call(fnDisableTelemetry, o.env); err != nil {
		return nil, err
	}
	const arena, defaultMemory = 1, 0
	if o.memory, err = o.out(fnCreateCPUMemory, arena, defaultMemory); err != nil {
		return nil, err
	}
	o.allocator, err = o.out(fnDefaultAllocator)
	return o, err
}

// session is one loaded model with one picture input and one chosen output.
type session struct {
	o             *ort
	handle        uintptr
	input, output *byte
	half          bool // the input is 16-bit
}

func (o *ort) open(model, output string, threads int, cuda bool, memoryLimit int64) (s *session, err error) {
	options, err := o.out(fnCreateSessionOptions)
	if err != nil {
		return nil, err
	}
	defer o.release(fnReleaseSessionOptions, options)
	const everything = 99
	if err := errors.Join(o.call(fnSetGraphOptimization, options, everything), o.call(fnSetIntraThreads, options, uintptr(threads))); err != nil {
		return nil, err
	}
	if cuda {
		if err := o.useCUDA(options, memoryLimit); err != nil {
			return nil, err
		}
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	path, err := nativePath(model)
	if err != nil {
		return nil, err
	}
	pin.Pin(path)
	s = &session{o: o, output: cstring(output)}
	if s.handle, err = o.out(fnCreateSession, o.env, uintptr(path), options); err != nil {
		return nil, err
	}
	name, err := o.out(fnInputName, s.handle, 0, o.allocator)
	if err != nil {
		return nil, err
	}
	s.input = cstring(text(name)) // the original lives as long as the process
	info, err := o.out(fnInputTypeInfo, s.handle, 0)
	if err != nil {
		return nil, err
	}
	defer o.release(fnReleaseTypeInfo, info)
	shape, err := o.out(fnTypeInfoToTensorInfo, info)
	if err != nil {
		return nil, err
	}
	kind, err := o.elementType(shape)
	if err == nil && kind != typeFloat32 && kind != typeFloat16 {
		err = errors.New("the model does not take floating point pixels")
	}
	s.half = kind == typeFloat16
	return s, err
}

func (o *ort) elementType(shape uintptr) (int32, error) {
	var pin runtime.Pinner
	defer pin.Unpin()
	kind := new(int32)
	pin.Pin(kind)
	err := o.call(fnElementType, shape, addr(kind))
	return *kind, err
}

func (o *ort) useCUDA(options uintptr, memoryLimit int64) error {
	cuda, err := o.out(fnCreateCUDAOptions)
	if err != nil {
		return err
	}
	defer o.release(fnReleaseCUDAOptions, cuda)
	settings := [][2]string{{"arena_extend_strategy", "kSameAsRequested"}, {"cudnn_conv_algo_search", "HEURISTIC"}}
	if memoryLimit > 0 {
		settings = append(settings, [2]string{"gpu_mem_limit", fmt.Sprint(memoryLimit)})
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	keys, values := make([]*byte, len(settings)), make([]*byte, len(settings))
	for i, s := range settings {
		keys[i], values[i] = cstring(s[0]), cstring(s[1])
		pin.Pin(keys[i])
		pin.Pin(values[i])
	}
	pin.Pin(&keys[0])
	pin.Pin(&values[0])
	if err := o.call(fnUpdateCUDAOptions, cuda, addr(&keys[0]), addr(&values[0]), uintptr(len(settings))); err != nil {
		return err
	}
	return o.call(fnAppendCUDA, options, cuda)
}

func (s *session) close() { s.o.release(fnReleaseSession, s.handle) }

// run evaluates a batch of pixels laid out as pictures, channels, rows,
// columns and returns one vector per picture.
func (s *session) run(pixels []float32, side int) ([][]float32, error) {
	count := len(pixels) / (3 * side * side)
	if count == 0 || count*3*side*side != len(pixels) {
		return nil, errors.New("unexpected number of pixels")
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	data, size, kind := unsafe.Pointer(&pixels[0]), 4*len(pixels), typeFloat32
	if s.half {
		short := make([]uint16, len(pixels))
		for i, v := range pixels {
			short[i] = toHalf(v)
		}
		data, size, kind = unsafe.Pointer(&short[0]), 2*len(short), typeFloat16
	}
	shape := &[4]int64{int64(count), 3, int64(side), int64(side)}
	pin.Pin(data)
	pin.Pin(shape)
	in, err := s.o.out(fnCreateTensor, s.o.memory, uintptr(data), uintptr(size), addr(shape), 4, uintptr(kind))
	if err != nil {
		return nil, err
	}
	defer s.o.release(fnReleaseValue, in)
	names, inputs, outputs, found := &[1]*byte{s.input}, &[1]uintptr{in}, &[1]*byte{s.output}, &[1]uintptr{}
	for _, p := range []any{s.input, s.output, names, inputs, outputs, found} {
		pin.Pin(p)
	}
	if err := s.o.call(fnRun, s.handle, 0, addr(names), addr(inputs), 1, addr(outputs), 1, addr(found)); err != nil {
		return nil, err
	}
	defer s.o.release(fnReleaseValue, found[0])
	return s.o.vectors(found[0], count)
}

func (o *ort) vectors(value uintptr, count int) ([][]float32, error) {
	info, err := o.out(fnTensorShape, value)
	if err != nil {
		return nil, err
	}
	defer o.release(fnReleaseTensorShape, info)
	rank, err := o.out(fnDimensionsCount, info)
	if err != nil {
		return nil, err
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	shape := new([2]int64)
	pin.Pin(shape)
	if rank != 2 {
		return nil, errors.New("the model's output is not one vector per picture")
	}
	if err := o.call(fnDimensions, info, addr(shape), 2); err != nil {
		return nil, err
	}
	kind, err := o.elementType(info)
	if err != nil {
		return nil, err
	}
	width := int(shape[1])
	if int(shape[0]) != count || width < 1 || width > 1<<16 || kind != typeFloat32 && kind != typeFloat16 {
		return nil, errors.New("the model's output has an unexpected shape or type")
	}
	p, err := o.out(fnTensorData, value)
	if err != nil {
		return nil, err
	}
	at := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	out := make([][]float32, count)
	for i := range out {
		out[i] = make([]float32, width)
		if kind == typeFloat32 {
			copy(out[i], unsafe.Slice((*float32)(at), count*width)[i*width:])
			continue
		}
		for j, v := range unsafe.Slice((*uint16)(at), count*width)[i*width:][:width] {
			out[i][j] = fromHalf(v)
		}
	}
	return out, nil
}

// toHalf converts to IEEE 754 half precision. Pixels are small and never
// subnormal in a way that matters, so those become zero.
func toHalf(f float32) uint16 {
	b := math.Float32bits(f)
	sign, exponent, fraction := uint16(b>>16&0x8000), int(b>>23&0xff)-112, b&0x7fffff
	switch {
	case exponent <= 0:
		return sign
	case exponent >= 31:
		return sign | 0x7c00
	}
	h := uint32(exponent)<<10 | fraction>>13
	if rest := fraction & 0x1fff; rest > 0x1000 || rest == 0x1000 && h&1 == 1 {
		h++ // may carry into the exponent, which is correct
	}
	return sign | uint16(h)
}

func fromHalf(h uint16) float32 {
	sign, exponent, fraction := uint32(h&0x8000)<<16, uint32(h>>10&31), uint32(h&0x3ff)
	switch exponent {
	case 0:
		v := float32(fraction) / (1 << 24)
		if sign != 0 {
			v = -v
		}
		return v
	case 31:
		return math.Float32frombits(sign | 0xff<<23 | fraction<<13)
	}
	return math.Float32frombits(sign | (exponent+112)<<23 | fraction<<13)
}
