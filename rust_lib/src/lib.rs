use std::sync::atomic::{AtomicU64, Ordering};
use std::thread;

#[repr(C)]
pub struct RingBuffer {
    pub head: AtomicU64, // Written by producer (Go), read by consumer (Rust)
    pub tail: AtomicU64, // Written by consumer (Rust), read by producer (Go)
    pub capacity: u64,
    pub data: *mut u8,
}

unsafe impl Send for RingBuffer {}
unsafe impl Sync for RingBuffer {}

#[no_mangle]
pub extern "C" fn start_rust_worker(rb_ptr: *mut RingBuffer) {
    let rb = unsafe { &*rb_ptr };
    
    thread::spawn(move || {
        let mut last_tail = rb.tail.load(Ordering::Relaxed);
        
        loop {
            let head = rb.head.load(Ordering::Acquire);
            if head != last_tail {
                let offset = (last_tail % rb.capacity) as usize;
                let val = unsafe { *rb.data.add(offset) };
                
                last_tail += 1;
                rb.tail.store(last_tail, Ordering::Release);
                
                if val == 255 {
                    break;
                }
            } else {
                // Tighter spin for benchmark
                std::hint::spin_loop();
            }
        }
    });
}

#[no_mangle]
pub extern "C" fn direct_cgo_call(val: u8) -> u8 {
    // Minimal work to measure CGO overhead
    val.wrapping_add(1)
}
