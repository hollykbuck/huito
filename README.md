# Huito: High-Performance Go/Rust Interop via Shared Memory

This project is a Proof of Concept (PoC) demonstrating an ultra-high-performance, zero-copy architecture for communicating between Go and Rust. It bypasses traditional CGO limitations by utilizing off-heap shared memory, a slot-based RingBuffer, and `purego` for dynamic library loading.

## Key Features

*   **Zero-Copy Potential**: Data is written directly into off-heap memory slots. No memory is copied between Go and Rust during the transfer.
*   **Asynchronous Pipelining**: Go (Producer) and Rust (Consumer) run completely asynchronously. Go does not block waiting for Rust to finish processing.
*   **100% Pure Go**: Uses `github.com/ebitengine/purego` to load the Rust dynamic library (`.so`). Can be compiled with `CGO_ENABLED=0`, eliminating the need for a C toolchain during the Go build process.
*   **Slot-Based Descriptor Ring**: Optimized for large payloads (e.g., 1MB chunks). The RingBuffer only stores slot indices, mitigating cache line contention and data copying overhead.

##  Architecture

1.  **Memory Allocation**: Go allocates a large contiguous block of memory completely outside of the Go Runtime Heap using `syscall.Mmap`.
2.  **Layout**: This memory is partitioned into:
    *   A Control Block (`RingBuffer` struct containing atomic `head` and `tail` pointers).
    *   A Data Pool divided into fixed-size slots (e.g., 1MB each).
3.  **Communication**:
    *   **Go (Producer)**: Finds the next available slot, writes data directly to it, and increments the atomic `head`.
    *   **Rust (Consumer)**: Spawns a native OS thread. It spins/waits on the `head` pointer. When new data is available, it reads the slot index, processes the data in-place (e.g., calculates a SHA256 hash), and increments the `tail`.

##  Prerequisites

*   Go 1.20+
*   Rust 1.70+ (with Cargo)
*   Linux OS (currently uses `syscall.Mmap` with Linux specific flags)

## How to Run

### 1. Build the Rust Library

First, compile the Rust code into a dynamic shared object (`.so`).

```bash
cd rust_lib
cargo build
cd ..
```

### 2. Run the Demonstration

Run the Go application to see the PoC in action. Go will pass 1MB blocks to Rust, and Rust will calculate the SHA256 hash natively.

```bash
# CGO is completely disabled!
CGO_ENABLED=0 LD_LIBRARY_PATH=./rust_lib/target/debug go run huito.go
```

### 3. Run the Benchmarks

To see the performance difference between synchronous CGO-style calls and the asynchronous RingBuffer, run the benchmark mode:

```bash
CGO_ENABLED=0 LD_LIBRARY_PATH=./rust_lib/target/debug go run huito.go bench
```

## Benchmark Results

*(Tested with 1MB payload per message, doing SHA256 calculation, on standard modern hardware)*

| Approach | Latency (per op) | Paradigm | Bottleneck |
| :--- | :--- | :--- | :--- |
| **Direct purego (Sync)** | ~2.62ms | Synchronous | Go must wait for Rust to finish hashing before sending the next byte. |
| **RingBuffer (Pipeline)** | **~1.17ms** | Asynchronous | **Over 2x Throughput!** Go writes continuously; Rust hashes in parallel. |

**Why is RingBuffer faster here?**
It's not about the function call overhead. It's about **Pipelining**. While Rust is busy calculating the SHA256 hash of Slot 0, Go is already filling Slot 1, Slot 2, and Slot 3. They work concurrently across multiple CPU cores without Go's garbage collector interfering with the shared payload.

## Project Structure

*   `huito.go`: The main Go application. Handles `mmap` allocation, `purego` initialization, and the Producer loop.
*   `rust_lib/src/lib.rs`: The Rust native library. Defines the C-compatible struct and the Consumer native thread.
*   `rust_lib/Cargo.toml`: Rust dependencies (includes `sha2` crate).
