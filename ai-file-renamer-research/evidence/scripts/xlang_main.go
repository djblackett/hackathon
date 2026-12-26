package main
/*
#cgo LDFLAGS: ${SRCDIR}/../rs/librsx.a -ldl -lpthread -lm
#include <stdint.h>
#include <stddef.h>
uint64_t rs_noop(uint64_t); uint64_t rs_count(const uint8_t*, size_t);
*/
import "C"
import ("encoding/binary";"fmt";"io";"os";"os/exec";"time";"unsafe";"sync")
func count(b []byte)(uint64,uint64){ m:=map[string]*uint32{}; w:=make([]byte,0,64); var n uint64
 for i:=0;i<=len(b);i++{ c:=byte(' '); if i<len(b){c=b[i]}; if c>='A'&&c<='Z'{c+=32}; if c>='a'&&c<='z'||c>='0'&&c<='9'{w=append(w,c)} else if len(w)>0{ n++; if p,ok:=m[string(w)];ok{*p++}else{x:=uint32(1);m[string(w)]=&x}; w=w[:0] } }; return n,uint64(len(m))}
func main(){ rs:=os.Args[1]; b,_:=os.ReadFile(os.Args[2])
 best:=time.Hour; var n,u uint64; for i:=0;i<5;i++{t:=time.Now(); n,u=count(b); if d:=time.Since(t);d<best{best=d}}; fmt.Printf("go   tokenise+count: %.0f MB/s tokens=%d uniq=%d\n",float64(len(b))/1e6/best.Seconds(),n,u)
 best=time.Hour; for i:=0;i<5;i++{t:=time.Now(); n=uint64(C.rs_count((*C.uint8_t)(unsafe.Pointer(&b[0])),C.size_t(len(b)))); if d:=time.Since(t);d<best{best=d}}; fmt.Printf("rust via cgo:        %.0f MB/s tokens=%d\n",float64(len(b))/1e6/best.Seconds(),n)
 t:=time.Now(); for i:=0;i<2000000;i++{C.rs_noop(C.uint64_t(i))}; fmt.Printf("cgo empty call: %.0f ns\n",float64(time.Since(t).Nanoseconds())/2e6)
 t=time.Now(); for i:=0;i<300;i++{exec.Command(rs,"noop").Run()}; fmt.Printf("spawn a Rust process per file: %.2f ms\n",time.Since(t).Seconds()*1000/300)
 t=time.Now(); for i:=0;i<300;i++{exec.Command(os.Args[3],"--version").Run()}; fmt.Printf("spawn ffprobe per file: %.2f ms\n",time.Since(t).Seconds()*1000/300)
 c:=exec.Command(rs,"serve"); in,_:=c.StdinPipe(); out,_:=c.StdoutPipe(); c.Start(); var r [8]byte
 call:=func(p []byte,op byte)uint64{ var h [5]byte; binary.LittleEndian.PutUint32(h[:],uint32(len(p))); h[4]=op; in.Write(h[:]); in.Write(p); io.ReadFull(out,r[:]); return binary.LittleEndian.Uint64(r[:])}
 for _,s:=range []int{0,4096,65536,1<<20}{ k:=2000; if s==1<<20{k=300}; t=time.Now(); for i:=0;i<k;i++{call(b[:s],0)}; fmt.Printf("persistent worker round trip, %7d-byte payload: %.1f us\n",s,float64(time.Since(t).Microseconds())/float64(k)) }
 // goroutine scaling of the pure Go path
 for _,w:=range []int{1,2,4}{ var wg sync.WaitGroup; t=time.Now(); for g:=0;g<w;g++{wg.Add(1);go func(){defer wg.Done();for i:=0;i<4/w;i++{count(b)}}()}; wg.Wait(); fmt.Printf("go 4 passes on %d goroutines: %.2f s\n",w,time.Since(t).Seconds()) }
}
