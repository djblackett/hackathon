#!/bin/bash
# Behaviour probes against the unmodified binary. Each probe uses its own new directory.
B=~/work/bin/renamer; P=$(mktemp -d); cd $P
export AI_SERVER_URL= OPENAI_API_KEY= OLLAMA_HOST=
echo "== P1 one unreadable image/PDF in a folder of good files (metadata-only)"
mkdir -p p1; for i in 1 2 3 4 5 6; do printf '# Heading number %s for quarterly budget\nbody\n' $i > p1/f$i; done
printf '%%PDF-1.4\ngarbage' > p1/f3x
timeout 20 $B --input p1 --output o1 --strategy metadata-only --report r1.json 2>&1 | tail -4; echo "exit=$?"; ls o1 2>/dev/null; ls r1.json
echo "== P2 --rename with colliding names (metadata-only)"
mkdir p2; printf '# Quarterly budget review\nversion A\n' > p2/a.md; printf '# Quarterly budget review\nversion B\n' > p2/b.md; printf '# Quarterly budget review\nversion C\n' > p2/c.md
timeout 20 $B --input p2 --rename --strategy metadata-only 2>&1 | tail -2; echo "files left:"; ls p2; cat p2/*
echo "== P3 more than 100 AI failures (auto, no backend)"
mkdir p3; for i in $(seq 1 150); do echo "zq$i" > p3/f$i.txt; done
timeout 15 $B --input p3 --output o3 --quiet 2>&1 | tail -3; echo "exit=${PIPESTATUS[0]} (124 = hung until killed)"
echo "== P4 60 AI failures: are the files in the report?"
mkdir p4; for i in $(seq 1 60); do echo "zq$i" > p4/f$i.txt; done; printf '# Quarterly budget review\n' > p4/good.md
timeout 15 $B --input p4 --output o4 --quiet --report r4.json 2>&1 | tail -1; python3 -c "import json;print('entries in report:',len(json.load(open('r4.json'))['entries']),'of 61')"
echo "== P5 Ollama answers 404 (model not pulled)"
cat > mock.py <<'PY'
import http.server,sys,json
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(s):
        n=int(s.headers['Content-Length']); body=s.rfile.read(n); open('last_prompt.json','wb').write(body)
        out=json.dumps({"error":"model 'mistral' not found"}).encode(); s.send_response(404); s.send_header('Content-Length',str(len(out))); s.end_headers(); s.wfile.write(out)
    def log_message(s,*a): pass
http.server.HTTPServer(('127.0.0.1',18080),H).serve_forever()
PY
python3 -I mock.py & M=$!; sleep 1
mkdir p5; echo "zq1" > p5/x.txt
OLLAMA_HOST=http://127.0.0.1:18080/api/generate timeout 15 $B --input p5 --output o5 --local --quiet --report r5.json 2>&1 | tail -2; python3 -c "import json;print([(e['suggested_name'],e['confidence'],e['method']) for e in json.load(open('r5.json'))['entries']])"; ls -A o5; 
echo "== P6 what metadata reaches the prompt when exiftool is present (stub with exiftool's default -json fields)"
mkdir bin p6; cat > bin/exiftool <<'X'
#!/bin/sh
echo '[{"SourceFile":"'"$2"'","FileName":"x.jpg","Directory":"/home/dave/private/medical","GPSLatitude":"46 deg 8 N","GPSLongitude":"60 deg 11 W","SerialNumber":"12345678","OwnerName":"Dave"}]'
X
chmod +x bin/exiftool; python3 -c "
import struct,zlib
def ch(t,d): return struct.pack('>I',len(d))+t+d+struct.pack('>I',zlib.crc32(t+d))
open('p6/f1234567890.png','wb').write(b'\x89PNG\r\n\x1a\n'+ch(b'IHDR',struct.pack('>IIBBBBB',8,8,8,0,0,0,0))+ch(b'IDAT',zlib.compress(b'\0'+b'\0'*8)*1)+ch(b'IEND',b''))"
PATH=$PWD/bin:$PATH OLLAMA_HOST=http://127.0.0.1:18080/api/generate timeout 15 $B --input p6 --output o6 --local --quiet 2>&1 | tail -1
python3 -c "
import json; p=json.load(open('last_prompt.json'))['prompt']; print(p[p.index('Evidence:'):][:600])"
kill $M
echo "== P7 detection probes (no extension)"
mkdir p7; python3 - <<'PY'
import json,os,wave,struct
open('p7/json-9kb','w').write(json.dumps({"title":"Quarterly budget review","rows":[{"i":i,"v":"abc"} for i in range(500)]}))
open('p7/prose-with-comma','w').write("Dear members, the annual general meeting is on Tuesday.\nPlease bring your card, your guest, and your questions.\nRegards, the committee\n")
open('p7/french-utf8','w',encoding='utf8').write("Procès-verbal de la réunion générale du comité d'école\nÉtaient présents: Hélène, René et Zoé\n")
open('p7/latin1','w',encoding='latin1').write("Procès-verbal de la réunion générale du comité d'école\n")
open('p7/utf16','w',encoding='utf-16').write("Annual general meeting minutes for the sailing club\n")
open('p7/chinese','w',encoding='utf8').write("# 二零二五年度财务报告\n公司收入增长\n")
open('p7/greek','w',encoding='utf8').write("# Πρακτικά γενικής συνέλευσης\nκείμενο\n")
t="x"*8191+"é"+" more text"; open('p7/utf8-split-at-8192','w',encoding='utf8').write("# Quarterly budget review\n"+("word "*1634)[:8192-26-1]+"é tail\n")
w=wave.open('p7/wavfile','wb'); w.setnchannels(1); w.setsampwidth(2); w.setframerate(8000); w.writeframes(b'\0\0'*8000); w.close()
open('p7/ole-doc','wb').write(bytes.fromhex('D0CF11E0A1B11AE1')+b'\0'*4000)
open('p7/webp','wb').write(b'RIFF\x24\0\0\0WEBPVP8 '+b'\0'*40)
open('p7/tiff','wb').write(b'II*\0'+b'\0'*400)
PY
for f in p7/*; do printf '%-26s ' $(basename $f); $B --explain $f 2>&1 | grep -E '^(detected_type|suggested_name|confidence)|no extractor|rror' | sed 's/^[0-9/]* [0-9:]* //' | tr '\n' ' ' | cut -c1-190; echo; done
echo "dir: $P"
