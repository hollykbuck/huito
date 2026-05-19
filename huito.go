package main

/*
#cgo LDFLAGS: -L./rust_lib/target/debug -lrust_lib
#include <stdint.h>

typedef struct {
    uint64_t head;
    uint64_t tail;
    uint64_t capacity;
    uint8_t* data;
} RingBuffer;

void start_rust_worker(RingBuffer* rb);
uint8_t direct_cgo_call(uint8_t val);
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
	fmt.Println("Go: Starting PoC on Linux")

	// 1. Allocate off-heap memory for the RingBuffer struct itself and the data buffer
	capacity := uint64(1024)
	structSize := unsafe.Sizeof(C.RingBuffer{})
	// Ensure alignment if needed, but here it's simple
	totalSize := structSize + uintptr(capacity)
	
	ptr := allocateOffHeap(totalSize)
	rb := (*C.RingBuffer)(ptr)
	
	rb.head = 0
	rb.tail = 0
	rb.capacity = C.uint64_t(capacity)
	rb.data = (*C.uint8_t)(unsafe.Pointer(uintptr(ptr) + structSize))

	fmt.Printf("Go: Allocated %d bytes at %p\n", totalSize, ptr)
	fmt.Printf("Go: RingBuffer struct at %p, data buffer at %p\n", ptr, rb.data)

	// 2. Start Rust worker
	C.start_rust_worker(rb)

	// 3. Go acts as the producer
	for i := uint8(0); i < 10; i++ {
		// Wait if full
		for {
			head := atomic.LoadUint64((*uint64)(&rb.head))
			tail := atomic.LoadUint64((*uint64)(&rb.tail))
			if head-tail < capacity {
				break
			}
			runtime.Gosched()
		}

		fmt.Printf("Go: Sending value: %d\n", i)
		
		head := atomic.LoadUint64((*uint64)(&rb.head))
		offset := head % capacity
		
		// Write data
		dataPtr := (*uint8)(unsafe.Pointer(uintptr(unsafe.Pointer(rb.data)) + uintptr(offset)))
		*dataPtr = i
		
		// Update head atomically with Release semantics (simulated by atomic.Store or Add)
		// Go's atomic operations provide sequential consistency which is stronger than Release.
		atomic.AddUint64((*uint64)(&rb.head), 1)
		
		time.Sleep(200 * time.Millisecond)
	}

	// Send exit signal (255)
	fmt.Println("Go: Sending exit signal (255)")
	for {
		head := atomic.LoadUint64((*uint64)(&rb.head))
		tail := atomic.LoadUint64((*uint64)(&rb.tail))
		if head-tail < capacity {
			break
		}
		runtime.Gosched()
	}
	head := atomic.LoadUint64((*uint64)(&rb.head))
	offset := head % capacity
	dataPtr := (*uint8)(unsafe.Pointer(uintptr(unsafe.Pointer(rb.data)) + uintptr(offset)))
	*dataPtr = 255
	atomic.AddUint64((*uint64)(&rb.head), 1)

	// Wait a bit for Rust to finish
	fmt.Println("Go: Waiting for Rust worker to process...")
	time.Sleep(2 * time.Second)
	fmt.Println("Go: Done")
	
	runtime.KeepAlive(rb)
}

func runBenchmarks() {
	fmt.Println("Running benchmarks (Batch of 1000)...")
	
	iterations := 10000
	batchSize := 1000
	
	// 1. Direct CGO benchmark
	start := time.Now()
	for i := 0; i < iterations; i++ {
		for j := 0; j < batchSize; j++ {
			C.direct_cgo_call(C.uint8_t(j % 250))
		}
	}
	elapsed := time.Since(start)
	totalOps := iterations * batchSize
	fmt.Printf("Direct CGO: %v ops, %v per op\n", totalOps, elapsed/time.Duration(totalOps))

	// 2. RingBuffer benchmark
	capacity := uint64(1024 * 128)
	structSize := unsafe.Sizeof(C.RingBuffer{})
	totalSize := structSize + uintptr(capacity)
	ptr := allocateOffHeap(totalSize)
	rb := (*C.RingBuffer)(ptr)
	rb.head = 0
	rb.tail = 0
	rb.capacity = C.uint64_t(capacity)
	rb.data = (*C.uint8_t)(unsafe.Pointer(uintptr(ptr) + structSize))

	C.start_rust_worker(rb)

	start = time.Now()
	for i := 0; i < iterations; i++ {
		// Producer local head
		head := atomic.LoadUint64((*uint64)(&rb.head))
		
		for j := 0; j < batchSize; j++ {
			// Wait if full
			for {
				tail := atomic.LoadUint64((*uint64)(&rb.tail))
				if head-tail < capacity {
					break
				}
				runtime.Gosched()
			}

			offset := head % capacity
			dataPtr := (*uint8)(unsafe.Pointer(uintptr(unsafe.Pointer(rb.data)) + uintptr(offset)))
			*dataPtr = uint8(j % 250)
			head++
		}
		// Update shared head ONCE per batch
		atomic.StoreUint64((*uint64)(&rb.head), head)
	}
	elapsed = time.Since(start)
	fmt.Printf("RingBuffer: %v ops, %v per op\n", totalOps, elapsed/time.Duration(totalOps))
    
    // ... cleanup ...
}
