package colorprofile

import (
	"context"
	_ "embed"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

//go:embed wasm/lcms.wasm
var lcmsWasm []byte

var (
	initializeOnce sync.Once
	lcmsRuntime    wazero.Runtime
	lcmsCompiled   wazero.CompiledModule
	lcmsError      error
	lcmsMu         sync.Mutex
	lcmsIdle       []*lcmsWorker
	lcmsCreated    int
	lcmsNotify     = make(chan struct{})
	lcmsReapTimer  *time.Timer
)

const lcmsIdleTimeout = 45 * time.Second

func notifyLCMSLocked() {
	close(lcmsNotify)
	lcmsNotify = make(chan struct{})
}

func scheduleLCMSReapLocked() {
	if lcmsReapTimer != nil {
		lcmsReapTimer.Reset(lcmsIdleTimeout)
		return
	}
	lcmsReapTimer = time.AfterFunc(lcmsIdleTimeout, ReleaseIdleWorkers)
}

// ReleaseIdleWorkers closes idle WASM instances so linear memory does not stay resident indefinitely.
func ReleaseIdleWorkers() {
	lcmsMu.Lock()
	if len(lcmsIdle) == 0 {
		lcmsMu.Unlock()
		return
	}
	toClose := lcmsIdle
	lcmsIdle = nil
	lcmsCreated -= len(toClose)
	if lcmsCreated < 0 {
		lcmsCreated = 0
	}
	notifyLCMSLocked()
	lcmsMu.Unlock()
	for _, w := range toClose {
		if w != nil && w.m != nil {
			_ = w.m.Close(context.Background())
		}
	}
}

type lcmsWorker struct {
	m           api.Module
	mallocFn    api.Function
	freeFn      api.Function
	openProfFn  api.Function
	closeProfFn api.Function
	srgbProfFn  api.Function
	createXfFn  api.Function
	delXfFn     api.Function
	doXfFn      api.Function

	srgbProf  uint64
	inPtr     uint64
	inCap     int
	outPtr    uint64
	outCap    int
	lastHash  [32]byte
	lastInT   uint64
	lastOutT  uint64
	lastInt   uint64
	lastXf    uint64
	hasLastXf bool
}

func initializeLCMS() {
	ctx := context.Background()
	lcmsRuntime = wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(2048))
	data, err := callbackModule(lcmsWasm)
	if err != nil {
		lcmsError = err
		return
	}
	lcmsCompiled, lcmsError = lcmsRuntime.CompileModule(ctx, data)
	if lcmsError != nil {
		return
	}
	builder := lcmsRuntime.NewHostModuleBuilder("env")
	wasi := lcmsRuntime.NewHostModuleBuilder("wasi_snapshot_preview1")
	for _, definition := range lcmsCompiled.ImportedFunctions() {
		module, name, _ := definition.Import()
		if module != "env" && module != "wasi_snapshot_preview1" {
			continue
		}
		target := builder
		if module == "wasi_snapshot_preview1" {
			target = wasi
		}
		target.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(ctx context.Context, m api.Module, stack []uint64) {
			switch {
			case strings.HasPrefix(name, "invoke_"):
				args := stack[:len(definition.ParamTypes())]
				result, err := m.ExportedFunction("imageflow_"+name).Call(ctx, args...)
				if err != nil {
					panic(err)
				}
				copy(stack, result)
			case name == "emscripten_memcpy_js":
				data, ok := m.Memory().Read(uint32(stack[1]), uint32(stack[2]))
				if !ok || !m.Memory().Write(uint32(stack[0]), data) {
					panic("WASM 内存复制越界")
				}
			case name == "emscripten_date_now":
				stack[0] = math.Float64bits(float64(time.Now().UnixMilli()))
			case name == "emscripten_resize_heap":
				pages := (stack[0] + 65535) / 65536
				current, _ := m.Memory().Grow(0)
				ok := true
				if pages > uint64(current) {
					_, ok = m.Memory().Grow(uint32(pages) - current)
				}
				stack[0] = 0
				if ok {
					stack[0] = 1
				}
			case strings.HasPrefix(name, "__syscall_"):
				stack[0] = uint64(uint32(0xffffffda))
			case name == "fd_read" || name == "fd_close":
				stack[0] = 8
			case name == "fd_seek":
				stack[0] = 29
			case name == "fd_write":
				if stack[0] != 1 && stack[0] != 2 {
					stack[0] = 8
					return
				}
				total := uint32(0)
				for i := uint32(0); i < uint32(stack[2]); i++ {
					n, ok := m.Memory().ReadUint32Le(uint32(stack[1]) + i*8 + 4)
					if !ok {
						panic("WASM 日志缓冲区越界")
					}
					total += n
				}
				if !m.Memory().WriteUint32Le(uint32(stack[3]), total) {
					panic("WASM 日志计数越界")
				}
				stack[0] = 0
			case name == "_tzset_js":
				m.Memory().WriteUint32Le(uint32(stack[0]), 0)
				m.Memory().WriteUint32Le(uint32(stack[1]), 0)
				m.Memory().Write(uint32(stack[2]), []byte("UTC\x00"))
			case name == "_gmtime_js":
				t := time.Unix(int64(uint64(uint32(stack[0]))|uint64(uint32(stack[1]))<<32), 0).UTC()
				for i, n := range []int{t.Second(), t.Minute(), t.Hour(), t.Day(), int(t.Month()) - 1, t.Year() - 1900, int(t.Weekday()), t.YearDay() - 1, 0} {
					m.Memory().WriteUint32Le(uint32(stack[2])+uint32(i*4), uint32(n))
				}
			default:
				panic("Little CMS 执行异常：" + name)
			}
		}), definition.ParamTypes(), definition.ResultTypes()).Export(name)
	}
	_, lcmsError = builder.Instantiate(ctx)
	if lcmsError == nil {
		_, lcmsError = wasi.Instantiate(ctx)
	}
}

func acquireLCMS() (context.Context, *lcmsWorker, func(), error) {
	initializeOnce.Do(initializeLCMS)
	if lcmsError != nil {
		return nil, nil, nil, lcmsError
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	var w *lcmsWorker
	for {
		lcmsMu.Lock()
		if n := len(lcmsIdle); n > 0 {
			w = lcmsIdle[n-1]
			lcmsIdle[n-1] = nil
			lcmsIdle = lcmsIdle[:n-1]
			lcmsMu.Unlock()
			break
		}
		if lcmsCreated < 4 {
			lcmsCreated++
			lcmsMu.Unlock()
			var err error
			w, err = newLCMSWorker(ctx)
			if err != nil {
				lcmsMu.Lock()
				lcmsCreated--
				notifyLCMSLocked()
				lcmsMu.Unlock()
				cancel()
				return nil, nil, nil, err
			}
			break
		}
		waitCh := lcmsNotify
		lcmsMu.Unlock()
		select {
		case <-waitCh:
		case <-ctx.Done():
			cancel()
			return nil, nil, nil, ctx.Err()
		}
	}
	release := func() {
		if w != nil {
			lcmsMu.Lock()
			lcmsIdle = append(lcmsIdle, w)
			notifyLCMSLocked()
			scheduleLCMSReapLocked()
			lcmsMu.Unlock()
		}
		cancel()
	}
	return ctx, w, release, nil
}

func newLCMSWorker(ctx context.Context) (*lcmsWorker, error) {
	m, err := lcmsRuntime.InstantiateModule(ctx, lcmsCompiled, wazero.NewModuleConfig().WithName("").WithStartFunctions("__wasm_call_ctors"))
	if err != nil {
		return nil, fmt.Errorf("初始化 Little CMS 失败：%w", err)
	}
	w := &lcmsWorker{
		m:           m,
		mallocFn:    m.ExportedFunction("malloc"),
		freeFn:      m.ExportedFunction("free"),
		openProfFn:  m.ExportedFunction("cmsOpenProfileFromMem"),
		closeProfFn: m.ExportedFunction("cmsCloseProfile"),
		srgbProfFn:  m.ExportedFunction("cmsCreate_sRGBProfile"),
		createXfFn:  m.ExportedFunction("cmsCreateTransform"),
		delXfFn:     m.ExportedFunction("cmsDeleteTransform"),
		doXfFn:      m.ExportedFunction("cmsDoTransform"),
	}
	if w.mallocFn == nil || w.openProfFn == nil || w.srgbProfFn == nil || w.createXfFn == nil || w.doXfFn == nil {
		m.Close(context.Background())
		return nil, fmt.Errorf("Little CMS 缺少必要导出函数")
	}
	res, err := w.srgbProfFn.Call(ctx)
	if err != nil || len(res) == 0 || res[0] == 0 {
		m.Close(context.Background())
		return nil, fmt.Errorf("无法创建 sRGB 配置")
	}
	w.srgbProf = res[0]
	return w, nil
}

func (w *lcmsWorker) alloc(ctx context.Context, n int) (uint64, error) {
	res, err := w.mallocFn.Call(ctx, uint64(n))
	if err != nil {
		return 0, fmt.Errorf("Little CMS malloc：%w", err)
	}
	if len(res) == 0 || res[0] == 0 {
		return 0, fmt.Errorf("Little CMS 内存不足")
	}
	return res[0], nil
}

func (w *lcmsWorker) free(ctx context.Context, ptr uint64) {
	if w.freeFn != nil && ptr != 0 {
		_, _ = w.freeFn.Call(ctx, ptr)
	}
}

func (w *lcmsWorker) ensureBuffers(ctx context.Context, inBytes, outBytes int) error {
	if inBytes > w.inCap {
		w.free(ctx, w.inPtr)
		p, err := w.alloc(ctx, inBytes)
		if err != nil {
			w.inPtr, w.inCap = 0, 0
			return err
		}
		w.inPtr, w.inCap = p, inBytes
	}
	if outBytes > w.outCap {
		w.free(ctx, w.outPtr)
		p, err := w.alloc(ctx, outBytes)
		if err != nil {
			w.outPtr, w.outCap = 0, 0
			return err
		}
		w.outPtr, w.outCap = p, outBytes
	}
	return nil
}

func (w *lcmsWorker) getTransform(ctx context.Context, profile []byte, hash [32]byte, inType, outType, intent uint64) (uint64, error) {
	if w.hasLastXf && w.lastHash == hash && w.lastInT == inType && w.lastOutT == outType && w.lastInt == intent {
		return w.lastXf, nil
	}
	if w.hasLastXf && w.delXfFn != nil && w.lastXf != 0 {
		_, _ = w.delXfFn.Call(ctx, w.lastXf)
		w.hasLastXf = false
	}
	ptr, err := w.alloc(ctx, len(profile))
	if err != nil {
		return 0, err
	}
	defer w.free(ctx, ptr)
	if !w.m.Memory().Write(uint32(ptr), profile) {
		return 0, fmt.Errorf("ICC 写入超出 WASM 内存")
	}
	res, err := w.openProfFn.Call(ctx, ptr, uint64(len(profile)))
	if err != nil {
		return 0, fmt.Errorf("Little CMS cmsOpenProfileFromMem：%w", err)
	}
	src := res[0]
	if src == 0 {
		return 0, fmt.Errorf("Little CMS 无法读取源 ICC")
	}
	if w.closeProfFn != nil {
		defer func() { _, _ = w.closeProfFn.Call(ctx, src) }()
	}
	xRes, err := w.createXfFn.Call(ctx, src, inType, w.srgbProf, outType, intent, 0x2000)
	if err != nil {
		return 0, fmt.Errorf("Little CMS cmsCreateTransform：%w", err)
	}
	xf := xRes[0]
	if xf == 0 {
		return 0, fmt.Errorf("Little CMS 无法创建色彩转换")
	}
	w.lastHash, w.lastInT, w.lastOutT, w.lastInt, w.lastXf, w.hasLastXf = hash, inType, outType, intent, xf, true
	return xf, nil
}
