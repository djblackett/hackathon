//! Integer kernels that mirror internal/imaging/pixel bit for bit.

use std::sync::LazyLock;

pub struct Reduced {
    pub w: usize,
    pub h: usize,
    pub rgb: Vec<u8>,
    pub transparent: usize,
}

/// A source that converts one row to RGB over white and counts its
/// transparent pixels.
pub trait Rows {
    fn size(&self) -> (usize, usize);
    fn read(&self, y: usize, dst: &mut [u8]) -> usize;
}

pub struct Rgba<'a>(pub &'a [u8], pub usize, pub usize);
pub struct Rgb<'a>(pub &'a [u8], pub usize, pub usize);
pub struct Gray<'a>(pub &'a [u8], pub usize, pub usize);

#[inline]
fn over(v: u8, a: u8) -> u8 {
    ((v as u32 * a as u32 + 255 * (255 - a as u32) + 127) / 255) as u8
}

impl Rows for Rgba<'_> {
    fn size(&self) -> (usize, usize) {
        (self.1, self.2)
    }
    fn read(&self, y: usize, dst: &mut [u8]) -> usize {
        let mut clear = 0;
        for (s, d) in self.0[4 * self.1 * y..][..4 * self.1].chunks_exact(4).zip(dst.chunks_exact_mut(3)) {
            if s[3] == 255 {
                d.copy_from_slice(&s[..3]);
            } else {
                clear += 1;
                for c in 0..3 {
                    d[c] = over(s[c], s[3]);
                }
            }
        }
        clear
    }
}

impl Rows for Rgb<'_> {
    fn size(&self) -> (usize, usize) {
        (self.1, self.2)
    }
    fn read(&self, y: usize, dst: &mut [u8]) -> usize {
        dst.copy_from_slice(&self.0[3 * self.1 * y..][..3 * self.1]);
        0
    }
}

impl Rows for Gray<'_> {
    fn size(&self) -> (usize, usize) {
        (self.1, self.2)
    }
    fn read(&self, y: usize, dst: &mut [u8]) -> usize {
        for (v, d) in self.0[self.1 * y..][..self.1].iter().zip(dst.chunks_exact_mut(3)) {
            d.fill(*v);
        }
        0
    }
}

pub fn target(w: usize, h: usize, limit: usize) -> (usize, usize) {
    let long = w.max(h);
    if long > limit {
        ((w * limit / long).max(1), (h * limit / long).max(1))
    } else {
        (w, h)
    }
}

pub fn reduce(src: &impl Rows, limit: usize) -> Reduced {
    let (w, h) = src.size();
    let (ww, wh) = target(w, h, limit);
    let mut out = Reduced { w: ww, h: wh, rgb: vec![0; 3 * ww * wh], transparent: 0 };
    if (ww, wh) == (w, h) {
        for (y, row) in out.rgb.chunks_exact_mut(3 * w).enumerate() {
            out.transparent += src.read(y, row);
        }
        return out;
    }
    let edge: Vec<usize> = (0..=ww).map(|i| i * w / ww).collect();
    let mut row = vec![0u8; 3 * w];
    let mut sums = vec![0u32; 3 * ww];
    let mut y = 0;
    for (dy, dst) in out.rgb.chunks_exact_mut(3 * ww).enumerate() {
        sums.fill(0);
        let (top, end) = (y, (dy + 1) * h / wh);
        while y < end {
            out.transparent += src.read(y, &mut row);
            for (e, s) in edge.windows(2).zip(sums.chunks_exact_mut(3)) {
                let (mut r, mut g, mut b) = (0u32, 0u32, 0u32);
                for p in row[3 * e[0]..3 * e[1]].chunks_exact(3) {
                    r += p[0] as u32;
                    g += p[1] as u32;
                    b += p[2] as u32;
                }
                s[0] += r;
                s[1] += g;
                s[2] += b;
            }
            y += 1;
        }
        for ((e, s), d) in edge.windows(2).zip(sums.chunks_exact(3)).zip(dst.chunks_exact_mut(3)) {
            let n = ((e[1] - e[0]) * (end - top)) as u32;
            for c in 0..3 {
                d[c] = ((s[c] + n / 2) / n) as u8;
            }
        }
    }
    out
}

pub fn luma(rgb: &[u8]) -> Vec<u8> {
    rgb.chunks_exact(3).map(|p| ((77 * p[0] as u32 + 150 * p[1] as u32 + 29 * p[2] as u32 + 128) >> 8) as u8).collect()
}

pub fn histogram(luma: &[u8]) -> [u32; 256] {
    let mut h = [0; 256];
    for &v in luma {
        h[v as usize] += 1;
    }
    h
}

pub struct Tones {
    pub mean: f64,
    pub deviation: f64,
    pub low: u8,
    pub high: u8,
}

pub fn tone(h: &[u32; 256]) -> Tones {
    let (mut n, mut sum, mut square) = (0u64, 0u64, 0u64);
    for (v, &c) in h.iter().enumerate() {
        n += c as u64;
        sum += c as u64 * v as u64;
        square += c as u64 * (v * v) as u64;
    }
    let mut t = Tones { mean: 0.0, deviation: 0.0, low: 0, high: 0 };
    if n == 0 {
        return t;
    }
    t.mean = sum as f64 / n as f64;
    t.deviation = ((n * square - sum * sum) as f64).sqrt() / n as f64;
    let (mut seen, mut low) = (0u64, false);
    for (v, &c) in h.iter().enumerate() {
        seen += c as u64;
        if !low && seen * 20 > n {
            t.low = v as u8;
            low = true;
        }
        if seen * 20 >= n * 19 {
            t.high = v as u8;
            break;
        }
    }
    t
}

pub struct Colours {
    pub bins: Vec<u32>,
    pub sums: Vec<[u32; 3]>,
    pub chromatic: usize,
    pub total: usize,
}

pub fn colours(rgb: &[u8]) -> Colours {
    let mut c = Colours { bins: vec![0; 4096], sums: vec![[0; 3]; 4096], chromatic: 0, total: rgb.len() / 3 };
    let bins: &mut [u32; 4096] = c.bins.as_mut_slice().try_into().unwrap();
    let sums: &mut [[u32; 3]; 4096] = c.sums.as_mut_slice().try_into().unwrap();
    for p in rgb.chunks_exact(3) {
        let (r, g, b) = (p[0], p[1], p[2]);
        let i = ((r >> 4) as usize) << 8 | ((g >> 4) as usize) << 4 | (b >> 4) as usize;
        bins[i] += 1;
        let s = &mut sums[i];
        s[0] += r as u32;
        s[1] += g as u32;
        s[2] += b as u32;
        c.chromatic += usize::from(r.max(g).max(b) - r.min(g).min(b) > 16);
    }
    c
}

impl Colours {
    pub fn occupied(&self) -> usize {
        self.bins.iter().filter(|&&v| v > 0 && v as u64 * 10000 >= self.total as u64).count()
    }

    pub fn dominant(&self, limit: usize) -> Vec<([u8; 3], f64)> {
        let mut bins = self.bins.clone();
        let mut out = Vec::new();
        while out.len() < limit {
            let mut best = 0;
            for (i, &v) in bins.iter().enumerate() {
                if v > bins[best] {
                    best = i;
                }
            }
            if bins[best] == 0 {
                break;
            }
            let (mut n, mut sum) = (0u64, [0u64; 3]);
            let near = |v: usize| v.saturating_sub(2)..=(v + 2).min(15);
            for i in near(best >> 8) {
                for j in near(best >> 4 & 15) {
                    for k in near(best & 15) {
                        let at = i << 8 | j << 4 | k;
                        n += bins[at] as u64;
                        if bins[at] > 0 {
                            for (s, &v) in sum.iter_mut().zip(&self.sums[at]) {
                                *s += v as u64;
                            }
                            bins[at] = 0;
                        }
                    }
                }
            }
            if n * 50 < self.total as u64 {
                break;
            }
            out.push((sum.map(|s| ((s + n / 2) / n) as u8), n as f64 / self.total as f64));
        }
        out
    }
}

fn shrink(luma: &[u8], w: usize, h: usize, ww: usize, wh: usize) -> Vec<i64> {
    let mut out = Vec::with_capacity(ww * wh);
    for dy in 0..wh {
        let y0 = dy * h / wh;
        let y1 = ((dy + 1) * h / wh).max(y0 + 1);
        for dx in 0..ww {
            let x0 = dx * w / ww;
            let x1 = ((dx + 1) * w / ww).max(x0 + 1);
            let sum: i64 = (y0..y1).map(|y| luma[y * w + x0..y * w + x1].iter().map(|&v| v as u32).sum::<u32>() as i64).sum();
            let n = ((y1 - y0) * (x1 - x0)) as i64;
            out.push((sum + n / 2) / n);
        }
    }
    out
}

static COSINE: LazyLock<[[i64; 32]; 8]> = LazyLock::new(|| {
    std::array::from_fn(|u| {
        std::array::from_fn(|x| (16384.0 * (((2 * x + 1) * u) as f64 * std::f64::consts::PI / 64.0).cos()).round() as i64)
    })
});

pub fn phash(luma: &[u8], w: usize, h: usize) -> u64 {
    if w == 0 || h == 0 {
        return 0;
    }
    let px = shrink(luma, w, h, 32, 32);
    let mut rows = [[0i64; 8]; 32];
    for (y, row) in rows.iter_mut().enumerate() {
        for (u, out) in row.iter_mut().enumerate() {
            *out = COSINE[u].iter().zip(&px[y * 32..]).map(|(c, p)| c * p).sum();
        }
    }
    let mut freq = [0i64; 64];
    for v in 0..8 {
        for u in 0..8 {
            freq[v * 8 + u] = (0..32).map(|y| rows[y][u] * COSINE[v][y]).sum();
        }
    }
    let mut order: [i64; 63] = freq[1..].try_into().unwrap();
    order.sort_unstable();
    (1..64).filter(|&i| freq[i] > order[31]).fold(0, |hash, i| hash | 1 << i)
}

pub fn dhash(luma: &[u8], w: usize, h: usize) -> u64 {
    if w == 0 || h == 0 {
        return 0;
    }
    let px = shrink(luma, w, h, 9, 8);
    let mut hash = 0;
    for y in 0..8 {
        for x in 0..8 {
            if px[y * 9 + x] < px[y * 9 + x + 1] {
                hash |= 1 << (y * 8 + x);
            }
        }
    }
    hash
}

#[derive(Default)]
pub struct Edges {
    pub strong: usize,
    pub flat: usize,
    pub total: usize,
}

pub fn edges(luma: &[u8], w: usize, h: usize) -> Edges {
    let mut e = Edges::default();
    if w < 3 || h < 3 {
        return e;
    }
    e.total = (w - 2) * (h - 2);
    for y in 1..h - 1 {
        let (a, b, c) = (&luma[(y - 1) * w..y * w], &luma[y * w..(y + 1) * w], &luma[(y + 1) * w..(y + 2) * w]);
        let (mut strong, mut flat) = (0u32, 0u32);
        for ((a, b), c) in a.windows(3).zip(b.windows(3)).zip(c.windows(3)) {
            let v = |p: &[u8], i: usize| p[i] as i16;
            let gx = v(a, 2) + 2 * v(b, 2) + v(c, 2) - v(a, 0) - 2 * v(b, 0) - v(c, 0);
            let gy = v(c, 0) + 2 * v(c, 1) + v(c, 2) - v(a, 0) - 2 * v(a, 1) - v(a, 2);
            let g = gx.abs() + gy.abs();
            strong += u32::from(g >= 128);
            flat += u32::from(g == 0);
        }
        e.strong += strong as usize;
        e.flat += flat as usize;
    }
    e
}

pub fn sharpness(luma: &[u8], w: usize, h: usize) -> f64 {
    if w < 3 || h < 3 {
        return 0.0;
    }
    let (mut sum, mut square) = (0i64, 0i64);
    for y in 1..h - 1 {
        let (a, b, c) = (&luma[(y - 1) * w..y * w], &luma[y * w..(y + 1) * w], &luma[(y + 1) * w..(y + 2) * w]);
        for part in 0..(w - 2).div_ceil(1024) {
            // Blocks keep the squares within 32 bits: 1024 * 1020^2 < 2^31.
            let (from, to) = (part * 1024, ((part + 1) * 1024).min(w - 2) + 2);
            let (mut s, mut q) = (0i32, 0i32);
            for ((a, b), c) in a[from..to].windows(3).zip(b[from..to].windows(3)).zip(c[from..to].windows(3)) {
                let v = 4 * b[1] as i32 - a[1] as i32 - c[1] as i32 - b[0] as i32 - b[2] as i32;
                s += v;
                q += v * v;
            }
            sum += s as i64;
            square += q as i64;
        }
    }
    let n = ((w - 2) * (h - 2)) as i64;
    (n * square - sum * sum) as f64 / (n as f64 * n as f64)
}

pub struct Text {
    pub like: usize,
    pub tiles: usize,
    pub area: [usize; 4],
}

pub fn text(luma: &[u8], w: usize, h: usize) -> Text {
    const SIDE: usize = 16;
    let mut t = Text { like: 0, tiles: 0, area: [w, h, 0, 0] };
    for ty in 0..h / SIDE {
        for tx in 0..w / SIDE {
            let (x, y) = (tx * SIDE, ty * SIDE);
            t.tiles += 1;
            let (mut low, mut high) = (255u8, 0u8);
            for j in 0..SIDE {
                for &v in &luma[(y + j) * w + x..][..SIDE] {
                    low = low.min(v);
                    high = high.max(v);
                }
            }
            if high.saturating_sub(low) < 96 {
                continue;
            }
            let quarter = (high - low) / 4;
            let (mut dark, mut light, mut steps) = (0usize, 0usize, 0usize);
            for j in 0..SIDE {
                let row: &[u8; SIDE] = luma[(y + j) * w + x..][..SIDE].try_into().unwrap();
                let (mut d, mut l, mut s) = (0u8, 0u8, 0u8);
                #[allow(clippy::needless_range_loop)] // written like the Go version
                for i in 0..SIDE {
                    d += u8::from(row[i] <= low + quarter);
                    l += u8::from(row[i] >= high - quarter);
                }
                for i in 1..SIDE {
                    s += u8::from(row[i].abs_diff(row[i - 1]) >= 48);
                }
                dark += d as usize;
                light += l as usize;
                steps += s as usize;
            }
            if !(16..=160).contains(&steps) || (dark + light) * 10 < SIDE * SIDE * 6 || dark.max(light) * 10 < SIDE * SIDE * 4 {
                continue;
            }
            t.like += 1;
            t.area = [t.area[0].min(x), t.area[1].min(y), t.area[2].max(x + SIDE), t.area[3].max(y + SIDE)];
        }
    }
    if t.like == 0 {
        t.area = [0; 4];
    }
    t
}
