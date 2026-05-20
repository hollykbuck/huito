use std::sync::atomic::{AtomicU64, Ordering};
use std::thread;
use sha2::{Sha256, Digest};

#[repr(C)]
pub struct RingBuffer {
    pub head: AtomicU64,
    pub tail: AtomicU64,
    pub capacity: u64,
    pub slot_size: u64,
    pub payload_base: *mut u8,
}

unsafe impl Send for RingBuffer {}
unsafe impl Sync for RingBuffer {}

#[no_mangle]
pub extern "C" fn start_rust_worker(rb_ptr: *mut RingBuffer) {
    let rb = unsafe { &*rb_ptr };
    
    thread::spawn(move || {
        println!("Rust: SHA256 Worker started");
        let mut last_tail = rb.tail.load(Ordering::Relaxed);
        
        loop {
            let head = rb.head.load(Ordering::Acquire);
            if head != last_tail {
                let slot_idx = last_tail % rb.capacity;
                let offset = slot_idx * rb.slot_size;
                
                let slot_ptr = unsafe { rb.payload_base.add(offset as usize) };
                
                // Read the first byte to check for exit
                let first_byte = unsafe { *slot_ptr };
                if first_byte == 255 {
                    println!("Rust: Received exit signal");
                    break;
                }

                // Calculate SHA256 of the 1MB slot
                let data = unsafe { std::slice::from_raw_parts(slot_ptr, rb.slot_size as usize) };
                let mut hasher = Sha256::new();
                hasher.update(data);
                let result = hasher.finalize();
                
                println!("Rust: Slot {} SHA256: {:x}...", slot_idx, result[0]);
                
                last_tail += 1;
                rb.tail.store(last_tail, Ordering::Release);
            } else {
                std::hint::spin_loop();
            }
        }
        println!("Rust: Worker exiting");
    });
}

#[no_mangle]
pub extern "C" fn direct_cgo_call(data: *const u8, len: i32) -> u8 {
    let data_slice = unsafe { std::slice::from_raw_parts(data, len as usize) };
    let mut hasher = Sha256::new();
    hasher.update(data_slice);
    let result = hasher.finalize();
    result[0] // Return first byte just to ensure it's not optimized away
}
