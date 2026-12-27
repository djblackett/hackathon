//! Experimental image analysis used to compare Go and Rust. Not a product.

pub mod ffi;
pub mod kernels;

use image::{DynamicImage, ImageDecoder, ImageReader, Limits};
use kernels::*;
use serde::Serialize;
use std::io::Cursor;

pub const SIDE: usize = 1024;

/// Field names match evidence.PixelMeasurements, so results compare directly.
#[derive(Serialize, Debug, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Measurements {
    pub width: usize,
    pub height: usize,
    pub transparent_share: f64,
    pub colours: Vec<Share>,
    pub colour_cells: usize,
    pub chromatic_share: f64,
    pub grayscale: bool,
    pub bilevel: bool,
    pub blank: bool,
    pub brightness: f64,
    pub deviation: f64,
    pub contrast: i32,
    pub light_share: f64,
    pub edge_share: f64,
    pub flat_share: f64,
    pub sharpness: f64,
    pub text_like_share: f64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub text_box: Option<[f64; 4]>,
    #[serde(rename = "phash", skip_serializing_if = "String::is_empty")]
    pub phash: String,
    #[serde(rename = "dhash", skip_serializing_if = "String::is_empty")]
    pub dhash: String,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Share {
    pub hex: String,
    pub share: f64,
}

fn share(n: usize, total: usize) -> f64 {
    if total == 0 {
        0.0
    } else {
        n as f64 / total as f64
    }
}

pub fn measure(r: &Reduced, source_pixels: usize) -> Measurements {
    let l = luma(&r.rgb);
    let hist = histogram(&l);
    let t = tone(&hist);
    let c = colours(&r.rgb);
    let e = edges(&l, r.w, r.h);
    let tiles = text(&l, r.w, r.h);
    let light: u32 = hist[200..].iter().sum();
    let extreme: u32 = hist[..=40].iter().sum::<u32>() + hist[215..].iter().sum::<u32>();
    let chromatic_share = share(c.chromatic, c.total);
    let blank = t.deviation < 2.0;
    let grayscale = chromatic_share < 0.005;
    let hashed = t.deviation >= 8.0 && r.w.min(r.h) >= 8;
    let b = tiles.area;
    Measurements {
        width: r.w,
        height: r.h,
        transparent_share: share(r.transparent, source_pixels),
        colours: c
            .dominant(5)
            .into_iter()
            .map(|(p, share)| Share { hex: format!("#{:02x}{:02x}{:02x}", p[0], p[1], p[2]), share })
            .collect(),
        colour_cells: c.occupied(),
        chromatic_share,
        grayscale,
        bilevel: grayscale && !blank && share(extreme as usize, l.len()) >= 0.95,
        blank,
        brightness: t.mean,
        deviation: t.deviation,
        contrast: t.high as i32 - t.low as i32,
        light_share: share(light as usize, l.len()),
        edge_share: share(e.strong, e.total),
        flat_share: share(e.flat, e.total),
        sharpness: sharpness(&l, r.w, r.h),
        text_like_share: share(tiles.like, tiles.tiles),
        text_box: (tiles.like > 0).then(|| [share(b[0], r.w), share(b[1], r.h), share(b[2], r.w), share(b[3], r.h)]),
        phash: if hashed { format!("{:016x}", phash(&l, r.w, r.h)) } else { String::new() },
        dhash: if hashed { format!("{:016x}", dhash(&l, r.w, r.h)) } else { String::new() },
    }
}

/// Decodes the first frame within the same budgets as imaging.Defaults.
pub fn decode(data: &[u8]) -> Result<DynamicImage, String> {
    let mut reader = ImageReader::new(Cursor::new(data)).with_guessed_format().map_err(|e| e.to_string())?;
    let mut limits = Limits::default();
    limits.max_alloc = Some(192 << 20);
    reader.limits(limits.clone());
    let mut d = reader.into_decoder().map_err(|e| e.to_string())?;
    let (w, h) = d.dimensions();
    if w as u64 * h as u64 > 100_000_000 || d.total_bytes() > 192 << 20 {
        return Err("limited".into());
    }
    d.set_limits(limits).map_err(|e| e.to_string())?;
    DynamicImage::from_decoder(d).map_err(|e| e.to_string())
}

pub fn reduce_image(m: &DynamicImage, limit: usize) -> Reduced {
    let (w, h) = (m.width() as usize, m.height() as usize);
    match m {
        DynamicImage::ImageRgb8(b) => reduce(&Rgb(b, w, h), limit),
        DynamicImage::ImageLuma8(b) => reduce(&Gray(b, w, h), limit),
        DynamicImage::ImageRgba8(b) => reduce(&Rgba(b, w, h), limit),
        other => reduce(&Rgba(&other.to_rgba8(), w, h), limit),
    }
}

/// The same reduction through a mature SIMD resizer. Rounding and block edges
/// differ slightly from `reduce`, so results are close and not identical.
pub fn reduce_simd(m: DynamicImage, limit: usize) -> Reduced {
    use fast_image_resize::{FilterType, ResizeAlg, ResizeOptions, Resizer};
    let (w, h) = (m.width() as usize, m.height() as usize);
    let (ww, wh) = target(w, h, limit);
    if (ww, wh) == (w, h) || !matches!(m, DynamicImage::ImageRgb8(_) | DynamicImage::ImageLuma8(_)) {
        return reduce_image(&m, limit);
    }
    let mut small = DynamicImage::new(ww as u32, wh as u32, m.color());
    let options = ResizeOptions::new().resize_alg(ResizeAlg::Convolution(FilterType::Box));
    if Resizer::new().resize(&m, &mut small, &options).is_err() {
        return reduce_image(&m, limit);
    }
    Reduced { w: ww, h: wh, rgb: small.into_rgb8().into_raw(), transparent: 0 }
}

pub fn analyze(data: &[u8]) -> Result<Measurements, String> {
    let m = decode(data)?;
    let pixels = m.width() as usize * m.height() as usize;
    Ok(measure(&reduce_image(&m, SIDE), pixels))
}

pub fn analyze_simd(data: &[u8]) -> Result<Measurements, String> {
    let m = decode(data)?;
    let pixels = m.width() as usize * m.height() as usize;
    Ok(measure(&reduce_simd(m, SIDE), pixels))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fixture(name: &str) -> Vec<u8> {
        std::fs::read(format!("{}/../../../internal/imaging/testdata/{name}", env!("CARGO_MANIFEST_DIR"))).unwrap()
    }

    #[test]
    fn reduction_averages_whole_blocks() {
        let src: Vec<u8> = (0..2).flat_map(|y| (0..4).flat_map(move |x| [40 * x + 10 * y; 3])).collect();
        let r = reduce(&Rgb(&src, 4, 2), 2);
        assert_eq!((r.w, r.h, r.rgb[0], r.rgb[3]), (2, 1, 25, 105));
    }

    #[test]
    fn transparency_is_composited_over_white() {
        let r = reduce(&Rgba(&[0, 0, 0, 0, 0, 0, 0, 255], 2, 1), 10);
        assert_eq!((r.rgb[0], r.rgb[3], r.transparent), (255, 0, 1));
    }

    #[test]
    fn extreme_shapes_do_not_panic() {
        for (w, h) in [(1, 1), (1, 7), (9, 1), (15, 15), (5000, 1), (1, 5000)] {
            let src: Vec<u8> = (0..3 * w * h).map(|i| (i * 7) as u8).collect();
            let m = measure(&reduce(&Rgb(&src, w, h), SIDE), w * h);
            assert!(m.sharpness.is_finite());
        }
    }

    #[test]
    fn hostile_input_is_an_error() {
        let png = fixture("text.png");
        let mut huge = png.clone();
        huge[16..24].copy_from_slice(&[0, 0, 0xea, 0x60, 0, 0, 0xea, 0x60]);
        for bad in [&png[..200], &huge[..], b"", b"RIFF\xff\xff\xff\x7fWEBPVP8 "] {
            assert!(analyze(bad).is_err());
        }
    }

    #[test]
    fn icons_with_rgb_png_entries_are_refused_by_the_library() {
        // The Go implementation reads this file.
        assert!(analyze(&fixture("png.ico")).is_err());
    }

    #[test]
    fn no_fixture_prefix_panics() {
        for name in ["metadata.jpg", "progressive.jpg", "lossy.webp", "lossless.webp", "animated.webp", "text.png", "bmp.ico"] {
            let data = fixture(name);
            assert!(analyze(&data).is_ok(), "{name}");
            for i in (0..data.len()).step_by(1 + data.len() / 40) {
                let _ = analyze(&data[..i]);
                let mut flipped = data.clone();
                flipped[i] ^= 0xff;
                let _ = analyze(&flipped);
            }
        }
    }
}
