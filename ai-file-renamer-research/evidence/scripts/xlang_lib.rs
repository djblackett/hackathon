use std::collections::HashMap;
pub fn count(b:&[u8])->(u64,u64){ let mut m:HashMap<Vec<u8>,u32>=HashMap::new(); let mut w:Vec<u8>=Vec::new(); let mut n=0u64;
 for &c in b.iter().chain(std::iter::once(&b' ')){ let l=c.to_ascii_lowercase(); if l.is_ascii_lowercase()||l.is_ascii_digit(){w.push(l)} else if !w.is_empty(){ n+=1; if let Some(x)=m.get_mut(&w){*x+=1}else{m.insert(w.clone(),1);} w.clear(); } } (n,m.len() as u64)}
#[no_mangle] pub extern "C" fn rs_noop(x:u64)->u64{x+1}
#[no_mangle] pub unsafe extern "C" fn rs_count(p:*const u8,n:usize)->u64{ let r=std::panic::catch_unwind(||count(std::slice::from_raw_parts(p,n)).0); r.unwrap_or(0)}
