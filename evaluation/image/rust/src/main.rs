//! Benchmark and worker entry points. The Go twin is evaluation/image/bench.

use imgx::{analyze, analyze_simd, decode, kernels, measure, reduce_image, reduce_simd, Measurements, SIDE};
use rayon::prelude::*;
use serde::Serialize;
use serde_json::{json, Value};
use std::hint::black_box;
use std::io::{self, BufRead, Read, Write};
use std::panic::catch_unwind;
use std::time::Instant;

#[cfg(feature = "count-alloc")]
mod counting {
    use std::alloc::{GlobalAlloc, Layout, System};
    use std::sync::atomic::{AtomicU64, Ordering::Relaxed};
    pub static COUNT: AtomicU64 = AtomicU64::new(0);
    pub static BYTES: AtomicU64 = AtomicU64::new(0);
    pub struct Counter;
    // SAFETY: every call is forwarded unchanged to the system allocator.
    unsafe impl GlobalAlloc for Counter {
        unsafe fn alloc(&self, l: Layout) -> *mut u8 {
            COUNT.fetch_add(1, Relaxed);
            BYTES.fetch_add(l.size() as u64, Relaxed);
            unsafe { System.alloc(l) }
        }
        unsafe fn alloc_zeroed(&self, l: Layout) -> *mut u8 {
            COUNT.fetch_add(1, Relaxed);
            BYTES.fetch_add(l.size() as u64, Relaxed);
            unsafe { System.alloc_zeroed(l) }
        }
        unsafe fn dealloc(&self, p: *mut u8, l: Layout) {
            unsafe { System.dealloc(p, l) }
        }
    }
    #[global_allocator]
    static ALLOCATOR: Counter = Counter;
    pub fn read() -> (u64, u64) {
        (COUNT.load(Relaxed), BYTES.load(Relaxed))
    }
}
#[cfg(not(feature = "count-alloc"))]
mod counting {
    pub fn read() -> (u64, u64) {
        (0, 0)
    }
}

fn read(path: &str) -> Vec<u8> {
    std::fs::read(path).unwrap_or_default()
}

/// Median of `n` runs in nanoseconds, after one unmeasured run.
fn time<T>(n: usize, mut f: impl FnMut() -> T) -> u64 {
    black_box(f());
    let mut t: Vec<u64> = (0..n)
        .map(|_| {
            let start = Instant::now();
            black_box(f());
            start.elapsed().as_nanos() as u64
        })
        .collect();
    t.sort_unstable();
    t[n / 2]
}

/// Raw files hold width and height as little-endian u32, then RGBA.
fn raw(path: &str) -> (Vec<u8>, usize, usize) {
    let b = read(path);
    let n = |i: usize| u32::from_le_bytes(b[i..i + 4].try_into().unwrap()) as usize;
    (b[8..].to_vec(), n(0), n(4))
}

fn stages(n: usize, paths: &[String]) {
    for path in paths {
        let (pix, w, h) = raw(path);
        let src = kernels::Rgba(&pix, w, h);
        let r = kernels::reduce(&src, SIDE);
        let l = kernels::luma(&r.rgb);
        let full = kernels::reduce(&src, usize::MAX).rgb;
        let ns = json!({
            "resize_1024": time(n, || kernels::reduce(&src, SIDE)),
            "thumbnail_256": time(n, || kernels::reduce(&src, 256)),
            "grayscale_full": time(n, || kernels::luma(&full)),
            "luma_histogram": time(n, || kernels::histogram(&l)),
            "colour_histogram": time(n, || kernels::colours(&r.rgb)),
            "dominant_colours": time(n, || kernels::colours(&r.rgb).dominant(5)),
            "phash": time(n, || kernels::phash(&l, r.w, r.h)),
            "edges": time(n, || kernels::edges(&l, r.w, r.h)),
            "blur": time(n, || kernels::sharpness(&l, r.w, r.h)),
            "text_tiles": time(n, || kernels::text(&l, r.w, r.h)),
            "combined": time(n, || measure(&kernels::reduce(&src, SIDE), w * h)),
        });
        println!("{}", json!({"path": path, "ns": ns, "result": measure(&r, w * h)}));
    }
}

fn decoding(n: usize, paths: &[String]) {
    for path in paths {
        let data = read(path);
        let Ok(m) = decode(&data) else {
            println!("{}", json!({"path": path, "error": true}));
            continue;
        };
        let p = m.width() as usize * m.height() as usize;
        println!(
            "{}",
            json!({"path": path, "ns": {
                "decode": time(n, || decode(&data).unwrap()),
                "analyse": time(n, || analyze(&data).unwrap()),
                "resize_simd": time(n, || reduce_simd(m.clone(), SIDE)) .saturating_sub(time(n, || m.clone())),
                "resize_same": time(n, || reduce_image(&m, SIDE)),
            }, "result": measure(&reduce_image(&m, SIDE), p), "simd": measure(&reduce_simd(m, SIDE), p)})
        );
    }
}

fn guarded(data: &[u8], simd: bool) -> Result<Measurements, String> {
    catch_unwind(|| if simd { analyze_simd(data) } else { analyze(data) }).unwrap_or_else(|_| Err("panic".into()))
}

#[derive(Serialize)]
struct Batch {
    images: usize,
    errors: usize,
    wall_s: f64,
    median_us: f64,
    p95_us: f64,
    max_us: f64,
    allocs: u64,
    alloc_bytes: u64,
    first_us: f64,
}

/// batch JOBS COUNT disk|memory exact|simd, with paths on standard input.
fn batch(jobs: usize, count: usize, memory: bool, simd: bool) {
    let paths: Vec<String> = io::stdin().lock().lines().map(Result::unwrap).collect();
    let loaded: Vec<Vec<u8>> = if memory { paths.iter().map(|p| read(p)).collect() } else { Vec::new() };
    let pool = rayon::ThreadPoolBuilder::new().num_threads(jobs).build().unwrap();
    let before = counting::read();
    let start = Instant::now();
    let done: Vec<(f64, bool)> = pool.install(|| {
        (0..count)
            .into_par_iter()
            .with_max_len(1)
            .map(|i| {
                let t = Instant::now();
                let r = if memory { guarded(&loaded[i % paths.len()], simd) } else { guarded(&read(&paths[i % paths.len()]), simd) };
                let ok = black_box(r).is_ok();
                (t.elapsed().as_secs_f64() * 1e6, ok)
            })
            .collect()
    });
    let wall_s = start.elapsed().as_secs_f64();
    let after = counting::read();
    let mut t: Vec<f64> = done.iter().map(|d| d.0).collect();
    let first_us = t[0];
    t.sort_unstable_by(f64::total_cmp);
    let b = Batch {
        images: count,
        errors: done.iter().filter(|d| !d.1).count(),
        wall_s,
        median_us: t[count / 2],
        p95_us: t[(count * 95 / 100).min(count - 1)],
        max_us: t[count - 1],
        allocs: after.0 - before.0,
        alloc_bytes: after.1 - before.1,
        first_us,
    };
    println!("{}", serde_json::to_string(&b).unwrap());
}

fn answer(path: &str) -> Value {
    match guarded(&read(path), false) {
        Ok(m) => json!({"path": path, "pixels": m}),
        Err(e) => json!({"path": path, "error": e}),
    }
}

/// One JSON array of paths per line in, one JSON array of results per line out.
fn serve(jobs: usize) {
    let pool = rayon::ThreadPoolBuilder::new().num_threads(jobs).build().unwrap();
    let mut out = io::BufWriter::new(io::stdout().lock());
    for line in io::stdin().lock().lines() {
        let Ok(paths) = line.map_err(drop).and_then(|l| serde_json::from_str::<Vec<String>>(&l).map_err(drop)) else { return };
        let results: Vec<Value> = pool.install(|| paths.par_iter().with_max_len(1).map(|p| answer(p)).collect());
        serde_json::to_writer(&mut out, &results).unwrap();
        out.write_all(b"\n").unwrap();
        out.flush().unwrap();
    }
}

/// Copies decoded pixels through the pipe: width, height, then RGBA.
fn serve_pixels() {
    let (mut input, mut out) = (io::stdin().lock(), io::stdout().lock());
    let mut head = [0u8; 8];
    let mut pix = Vec::new();
    while input.read_exact(&mut head).is_ok() {
        let w = u32::from_le_bytes(head[..4].try_into().unwrap()) as usize;
        let h = u32::from_le_bytes(head[4..].try_into().unwrap()) as usize;
        if w * h > 100_000_000 {
            return;
        }
        pix.resize(4 * w * h, 0);
        if input.read_exact(&mut pix).is_err() {
            return;
        }
        let m = measure(&kernels::reduce(&kernels::Rgba(&pix, w, h), SIDE), w * h);
        writeln!(out, "{}", serde_json::to_string(&m).unwrap()).unwrap();
        out.flush().unwrap();
    }
}

fn main() {
    // A caught panic is reported as a failed file, not as noise on stderr.
    std::panic::set_hook(Box::new(|_| {}));
    let args: Vec<String> = std::env::args().skip(1).collect();
    let number = |i: usize| args[i].parse::<usize>().expect("number");
    match args.first().map(String::as_str) {
        Some("noop") => {}
        Some("analyze") => args[1..].iter().for_each(|p| println!("{}", answer(p))),
        Some("stages") => stages(number(1), &args[2..]),
        Some("decode") => decoding(number(1), &args[2..]),
        Some("batch") => batch(number(1), number(2), args[3] == "memory", args[4] == "simd"),
        Some("serve") => serve(number(1)),
        Some("serve-pixels") => serve_pixels(),
        _ => {
            eprintln!("usage: imgx noop|analyze|stages|decode|batch|serve|serve-pixels ...");
            std::process::exit(2);
        }
    }
}
