package main

/*
#cgo LDFLAGS: -L./rust_lib/target/debug -lrust_lib
#include <stdint.h>

typedef struct {
    uint64_t head;
    uint64_t tail;
    uint64_t capacity;
    uint64_t slot_size;
    uint8_t* payload_base;
} RingBuffer;

void start_rust_worker(RingBuffer* rb);
uint8_t direct_cgo_call(uint8_t* data, int len);
*/
import "C"
import (
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

func allocateOffHeap(size uintptr) unsafe.Pointer {
	data, err := syscall.Mmap(-1, 0, int(size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		panic(fmt.Sprintf("Mmap failed: %v", err))
	}
	return unsafe.Pointer(&data[0])
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "bench" {
		runBenchmarks()
		return
	}
	fmt.Println("Go: Starting Large Payload (1MB) PoC")

	numSlots := uint64(10)
	slotSize := uint64(1024 * 1024) // 1MB
	structSize := unsafe.Sizeof(C.RingBuffer{})
	totalSize := structSize + uintptr(numSlots*slotSize)
	
	ptr := allocateOffHeap(totalSize)
	rb := (*C.RingBuffer)(ptr)
	
	rb.head = 0
	rb.tail = 0
	rb.capacity = C.uint64_t(numSlots)
	rb.slot_size = C.uint64_t(slotSize)
	rb.payload_base = (*C.uint8_t)(unsafe.Pointer(uintptr(ptr) + structSize))

	C.start_rust_worker(rb)

	for i := uint8(0); i < 5; i++ {
		// Wait if full
		for {
			head := atomic.LoadUint64((*uint64)(&rb.head))
			tail := atomic.LoadUint64((*uint64)(&rb.tail))
			if head-tail < numSlots {
				break
			}
			runtime.Gosched()
		}

		head := atomic.LoadUint64((*uint64)(&rb.head))
		slotIdx := head % numSlots
		offset := slotIdx * slotSize
		
		// Get pointer to the 1MB slot
		slotPtr := unsafe.Pointer(uintptr(unsafe.Pointer(rb.payload_base)) + uintptr(offset))
		
		fmt.Printf("Go: Writing 1MB to slot %d\n", slotIdx)
		// Simulate writing 1MB data (just the first byte for demo)
		*(*uint8)(slotPtr) = i
		
		atomic.AddUint64((*uint64)(&rb.head), 1)
		time.Sleep(500 * time.Millisecond)
	}

	// Exit signal
	head := atomic.LoadUint64((*uint64)(&rb.head))
	slotIdx := head % numSlots
	slotPtr := unsafe.Pointer(uintptr(unsafe.Pointer(rb.payload_base)) + uintptr(slotIdx*slotSize))
	*(*uint8)(slotPtr) = 255
	atomic.AddUint64((*uint64)(&rb.head), 1)

	time.Sleep(1 * time.Second)
	fmt.Println("Go: Done")
}

func runBenchmarks() {
	fmt.Println("Running 1MB Payload Benchmarks...")
	
	iterations := 1000
	slotSize := 1024 * 1024 // 1MB
	
	// Prepare dummy 1MB data
	dummyData := make([]byte, slotSize)
	for i := range dummyData {
		dummyData[i] = uint8(i % 250)
	}

	// 1. Direct CGO (Passing 1MB pointer)
	start := time.Now()
	for i := 0; i < iterations; i++ {
		C.direct_cgo_call((*C.uint8_t)(&dummyData[0]), C.int(slotSize))
	}
	elapsed := time.Since(start)
	fmt.Printf("Direct CGO (Passing Pointer): %v per op\n", elapsed/time.Duration(iterations))

	// 2. RingBuffer (1MB Slots)
	numSlots := uint64(128)
	structSize := unsafe.Sizeof(C.RingBuffer{})
	totalSize := structSize + uintptr(numSlots*uint64(slotSize))
	ptr := allocateOffHeap(totalSize)
	rb := (*C.RingBuffer)(ptr)
	rb.head = 0
	rb.tail = 0
	rb.capacity = C.uint64_t(numSlots)
	rb.slot_size = C.uint64_t(slotSize)
	rb.payload_base = (*C.uint8_t)(unsafe.Pointer(uintptr(ptr) + structSize))

	C.start_rust_worker(rb)

	// SCENARIO A: Go already has data in Shared Memory (Zero-copy)
	start = time.Now()
	for i := 0; i < iterations; i++ {
		head := atomic.LoadUint64((*uint64)(&rb.head))
		for {
			tail := atomic.LoadUint64((*uint64)(&rb.tail))
			if head-tail < numSlots {
				break
			}
		}
		atomic.AddUint64((*uint64)(&rb.head), 1)
	}
	elapsed = time.Since(start)
	fmt.Printf("RingBuffer (Zero-copy notification): %v per op\n", elapsed/time.Duration(iterations))

    // SCENARIO B: Go copies data from Heap to Shared Memory (One copy)
    start = time.Now()
	for i := 0; i < iterations; i++ {
		head := atomic.LoadUint64((*uint64)(&rb.head))
		for {
			tail := atomic.LoadUint64((*uint64)(&rb.tail))
			if head-tail < numSlots {
				break
			}
		}
        offset := (head % numSlots) * uint64(slotSize)
		slotPtr := unsafe.Pointer(uintptr(unsafe.Pointer(rb.payload_base)) + uintptr(offset))
		copy((*[1 << 20]byte)(slotPtr)[:], dummyData)
		atomic.AddUint64((*uint64)(&rb.head), 1)
	}
	elapsed = time.Since(start)
	fmt.Printf("RingBuffer (With 1MB Copy from Heap): %v per op\n", elapsed/time.Duration(iterations))
}
