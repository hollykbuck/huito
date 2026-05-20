package main

import (
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// RingBuffer matches the Rust #[repr(C)] layout exactly
type RingBuffer struct {
	head        uint64
	tail        uint64
	capacity    uint64
	slotSize    uint64
	payloadBase uintptr
}

var (
	start_rust_worker func(rb *RingBuffer)
	direct_rust_call  func(data uintptr, len int32) uint8
)

func initNative() {
	libPath := "./rust_lib/target/debug/librust_lib.so"
	lib, err := purego.Dlopen(libPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(fmt.Sprintf("Failed to load library: %v", err))
	}

	purego.RegisterLibFunc(&start_rust_worker, lib, "start_rust_worker")
	purego.RegisterLibFunc(&direct_rust_call, lib, "direct_cgo_call")
	fmt.Println("Native library loaded via purego")
}

func allocateOffHeap(size uintptr) unsafe.Pointer {
	data, err := syscall.Mmap(-1, 0, int(size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		panic(fmt.Sprintf("Mmap failed: %v", err))
	}
	return unsafe.Pointer(&data[0])
}

func main() {
	initNative()

	if len(os.Args) > 1 && os.Args[1] == "bench" {
		runBenchmarks()
		return
	}

	fmt.Println("Go: Starting purego + Large Payload (1MB) PoC")

	numSlots := uint64(10)
	slotSize := uint64(1024 * 1024)
	structSize := unsafe.Sizeof(RingBuffer{})
	totalSize := structSize + uintptr(numSlots*slotSize)

	ptr := allocateOffHeap(totalSize)
	rb := (*RingBuffer)(ptr)

	rb.head = 0
	rb.tail = 0
	rb.capacity = numSlots
	rb.slotSize = slotSize
	rb.payloadBase = uintptr(ptr) + structSize

	start_rust_worker(rb)

	for i := uint8(0); i < 5; i++ {
		for {
			head := atomic.LoadUint64(&rb.head)
			tail := atomic.LoadUint64(&rb.tail)
			if head-tail < numSlots {
				break
			}
			runtime.Gosched()
		}

		head := atomic.LoadUint64(&rb.head)
		slotIdx := head % numSlots
		offset := slotIdx * slotSize
		slotPtr := unsafe.Pointer(rb.payloadBase + uintptr(offset))

		fmt.Printf("Go: Writing 1MB to slot %d (Value: %d)\n", slotIdx, i)
		data := (*[1 << 20]byte)(slotPtr)
		for j := range data {
			data[j] = i + uint8(j%255)
		}

		atomic.AddUint64(&rb.head, 1)
		time.Sleep(200 * time.Millisecond)
	}

	// Exit signal
	head := atomic.LoadUint64(&rb.head)
	slotIdx := head % numSlots
	slotPtr := unsafe.Pointer(rb.payloadBase + uintptr(slotIdx*slotSize))
	*(*uint8)(slotPtr) = 255
	atomic.AddUint64(&rb.head, 1)

	time.Sleep(1 * time.Second)
	fmt.Println("Go: Done")
}

func runBenchmarks() {
	fmt.Println("Running 1MB SHA256 Benchmarks (purego)...")
	iterations := 500
	slotSize := 1024 * 1024

	dummyData := make([]byte, slotSize)
	for i := range dummyData {
		dummyData[i] = uint8(i % 255)
	}

	// 1. Direct purego call
	fmt.Println("Benchmarking direct_rust_call (Synchronous via purego)...")
	start := time.Now()
	dataPtr := uintptr(unsafe.Pointer(&dummyData[0]))
	for i := 0; i < iterations; i++ {
		direct_rust_call(dataPtr, int32(slotSize))
	}
	elapsed := time.Since(start)
	fmt.Printf("Direct purego (SHA256): %v per op\n", elapsed/time.Duration(iterations))

	// 2. RingBuffer (Pipelined)
	fmt.Println("Benchmarking RingBuffer (Asynchronous/Pipelined)...")
	numSlots := uint64(16)
	structSize := unsafe.Sizeof(RingBuffer{})
	totalSize := structSize + uintptr(numSlots*uint64(slotSize))
	ptr := allocateOffHeap(totalSize)
	rb := (*RingBuffer)(ptr)
	rb.head = 0
	rb.tail = 0
	rb.capacity = numSlots
	rb.slotSize = uint64(slotSize)
	rb.payloadBase = uintptr(ptr) + structSize

	start_rust_worker(rb)
	time.Sleep(100 * time.Millisecond)

	start = time.Now()
	for i := 0; i < iterations; i++ {
		for {
			head := atomic.LoadUint64(&rb.head)
			tail := atomic.LoadUint64(&rb.tail)
			if head-tail < numSlots {
				break
			}
			runtime.Gosched()
		}
		atomic.AddUint64(&rb.head, 1)
	}

	for {
		tail := atomic.LoadUint64(&rb.tail)
		if tail >= uint64(iterations) {
			break
		}
		runtime.Gosched()
	}
	elapsed = time.Since(start)
	fmt.Printf("RingBuffer purego (SHA256 Pipelined): %v per op\n", elapsed/time.Duration(iterations))
}
