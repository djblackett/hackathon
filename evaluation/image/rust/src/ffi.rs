//! A narrow C ABI. The caller owns every buffer. Nothing is retained, and no
//! panic crosses the boundary. An abort or stack overflow still would end the
//! host process, so this offers no fault isolation.

use crate::{analyze, kernels::Rgba, measure, Measurements, SIDE};
use std::panic::{catch_unwind, AssertUnwindSafe};

#[no_mangle]
pub extern "C" fn imgx_noop(v: i64) -> i64 {
    v
}

/// Writes JSON and returns its length, or -1 on failure, or -2 if `cap` is
/// too small.
unsafe fn respond(out: *mut u8, cap: usize, work: impl FnOnce() -> Result<Measurements, String>) -> i64 {
    match catch_unwind(AssertUnwindSafe(work)) {
        Ok(Ok(m)) => {
            let Ok(json) = serde_json::to_vec(&m) else { return -1 };
            if json.len() > cap {
                return -2;
            }
            // SAFETY: the caller guarantees `out` is valid for `cap` bytes.
            unsafe { std::ptr::copy_nonoverlapping(json.as_ptr(), out, json.len()) };
            json.len() as i64
        }
        _ => -1,
    }
}

/// Analyses an encoded file held by the caller.
///
/// # Safety
/// `data` must be readable for `len` bytes and `out` writable for `cap` bytes.
#[no_mangle]
pub unsafe extern "C" fn imgx_analyze(data: *const u8, len: usize, out: *mut u8, cap: usize) -> i64 {
    if data.is_null() || out.is_null() {
        return -1;
    }
    // SAFETY: guaranteed by the caller, see above.
    unsafe {
        let data = std::slice::from_raw_parts(data, len);
        respond(out, cap, || analyze(data))
    }
}

/// Measures decoded straight-alpha RGBA without copying it.
///
/// # Safety
/// `pix` must be readable for `4 * w * h` bytes and `out` writable for `cap`.
#[no_mangle]
pub unsafe extern "C" fn imgx_measure_rgba(pix: *const u8, w: usize, h: usize, out: *mut u8, cap: usize) -> i64 {
    let Some(len) = w.checked_mul(h).and_then(|n| n.checked_mul(4)) else { return -1 };
    if pix.is_null() || out.is_null() || len == 0 {
        return -1;
    }
    // SAFETY: guaranteed by the caller, see above.
    unsafe {
        let pix = std::slice::from_raw_parts(pix, len);
        respond(out, cap, || Ok(measure(&crate::kernels::reduce(&Rgba(pix, w, h), SIDE), w * h)))
    }
}
