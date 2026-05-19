use std::sync::atomic::{AtomicU64, Ordering};
use std::thread;

#[repr(C)]
pub struct RingBuffer {
    pub head: AtomicU64,
    pub tail: AtomicU64,
    pub capacity: u64,     // Total number of slots
    pub slot_size: u64,    // Size of each slot (e.g., 1MB)
    pub payload_base: *mut u8,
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
                // Get the slot index
                let slot_idx = last_tail % rb.capacity;
                let offset = slot_idx * rb.slot_size;
                
                // Access the payload in the slot
                let slot_ptr = unsafe { rb.payload_base.add(offset as usize) };
                
                // For PoC: Check the first byte of the 1MB payload
                let first_byte = unsafe { *slot_ptr };
                
                if first_byte == 255 {
                    break;
                }

                // Simulate processing 1MB data (e.g., checksum or just a log)
                // println!("Rust: Processed 1MB slot {}, first byte: {}", slot_idx, first_byte);
                
                last_tail += 1;
                rb.tail.store(last_tail, Ordering::Release);
            } else {
                std::hint::spin_loop();
            }
        }
    });
}

#[no_mangle]
pub extern "C" fn direct_cgo_call(data: *mut u8, len: i32) -> u8 {
    // Simulate some work on the data
    let val = unsafe { *data };
    val.wrapping_add(1)
}
