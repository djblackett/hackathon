#[path="lib.rs"] mod lib_; use lib_::count; use std::io::{Read,Write};
fn main(){ let a:Vec<String>=std::env::args().collect();
 match a[1].as_str(){ "noop"=>{}, 
 "bench"=>{ let b=std::fs::read(&a[2]).unwrap(); let mut best=f64::MAX; let mut r=(0,0); for _ in 0..5{ let t=std::time::Instant::now(); r=count(&b); best=best.min(t.elapsed().as_secs_f64()); } println!("rust tokenise+count: {:.0} MB/s tokens={} uniq={}",b.len() as f64/1e6/best,r.0,r.1);} 
 "serve"=>{ let mut i=std::io::stdin().lock(); let mut o=std::io::stdout().lock(); let mut h=[0u8;5]; let mut b=Vec::new(); while i.read_exact(&mut h).is_ok(){ let n=u32::from_le_bytes([h[0],h[1],h[2],h[3]]) as usize; b.resize(n,0); i.read_exact(&mut b).unwrap(); let r=if h[4]==1{count(&b).0}else{n as u64}; o.write_all(&r.to_le_bytes()).unwrap(); o.flush().unwrap(); } } _=>{} } }
