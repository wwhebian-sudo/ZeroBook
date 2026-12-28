package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type UploadServer struct {
	mu       sync.Mutex
	srv      *http.Server
	addr     string
	dir      string
	received int
	lastFile string
	running  bool
	onChange func()
}

func NewUploadServer(dir string, onChange func()) *UploadServer {
	return &UploadServer{dir: dir, onChange: onChange}
}

func localIPv4() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err == nil {
		defer conn.Close()
		if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			return ua.IP.String()
		}
	}
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
					return ipn.IP.String()
				}
			}
		}
	}
	return "127.0.0.1"
}

func (u *UploadServer) URL() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.addr == "" {
		return ""
	}
	return u.addr
}

func (u *UploadServer) Stats() (int, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.received, u.lastFile
}

func (u *UploadServer) Start() error {
	u.mu.Lock()
	if u.running {
		u.mu.Unlock()
		return nil
	}
	_ = os.MkdirAll(u.dir, 0755)
	mux := http.NewServeMux()
	mux.HandleFunc("/", u.handleIndex)
	mux.HandleFunc("/api/books", u.handleList)
	mux.HandleFunc("/api/upload", u.handleUpload)
	mux.HandleFunc("/api/delete", u.handleDelete)

	ln, err := net.Listen("tcp", ":8080")
	if err != nil {
		ln, err = net.Listen("tcp", ":0")
		if err != nil {
			u.mu.Unlock()
			return err
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	u.addr = fmt.Sprintf("http://%s:%d", localIPv4(), port)
	u.srv = &http.Server{Handler: mux}
	u.running = true
	u.mu.Unlock()

	go func() {
		_ = u.srv.Serve(ln)
	}()
	return nil
}

func (u *UploadServer) Stop() {
	u.mu.Lock()
	srv := u.srv
	u.running = false
	u.srv = nil
	u.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

func (u *UploadServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, uploadHTML)
}

func (u *UploadServer) handleList(w http.ResponseWriter, r *http.Request) {
	books, _ := ScanBooks(u.dir)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(books)
}

func isAllowedExt(name string) bool {
	_, _, ok := detectFormat(name)
	return ok
}

func (u *UploadServer) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseMultipartForm(128 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	saved := 0
	for _, fh := range files {
		base := filepath.Base(fh.Filename)
		if base == "" || base == "." || base == ".." || !isAllowedExt(base) {
			continue
		}
		src, err := fh.Open()
		if err != nil {
			continue
		}
		dstPath := filepath.Join(u.dir, base)
		dst, err := os.Create(dstPath)
		if err != nil {
			_ = src.Close()
			continue
		}
		_, err = io.Copy(dst, src)
		_ = dst.Close()
		_ = src.Close()
		if err == nil {
			saved++
			u.mu.Lock()
			u.received++
			u.lastFile = base
			u.mu.Unlock()
		}
	}
	if saved > 0 && u.onChange != nil {
		u.onChange()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = fmt.Fprintf(w, `{"saved":%d}`, saved)
}

func (u *UploadServer) handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	name := filepath.Base(r.URL.Query().Get("name"))
	if name == "" || name == "." || name == ".." {
		http.Error(w, "invalid name", http.StatusBadRequest)
		return
	}
	_ = os.Remove(filepath.Join(u.dir, name))
	if u.onChange != nil {
		u.onChange()
	}
	w.WriteHeader(http.StatusOK)
}

const uploadHTML = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>ZeroBook 局域网传书</title>
<style>
body{margin:0;padding:18px;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;background:#0e1012;color:#dce3ec}
.card{max-width:520px;margin:0 auto;background:#181b20;border:1px solid #2b313a;border-radius:14px;padding:18px}
h1{font-size:20px;margin:0 0 6px}p.sub{margin:0 0 14px;color:#8c96a5;font-size:13px}
.drop{border:2px dashed #3a5a80;border-radius:12px;padding:28px 16px;text-align:center;cursor:pointer;background:#12171d}
.drop.over{border-color:#60b2ff;background:#172230}
.btn{display:inline-block;margin-top:10px;padding:8px 16px;border-radius:8px;background:#2f6fb0;color:#fff;border:0;font-size:14px;cursor:pointer}
#msg{margin-top:12px;font-size:13px;color:#7ee2a8;min-height:18px}
ul{list-style:none;padding:0;margin:14px 0 0}
li{display:flex;justify-content:space-between;align-items:center;padding:8px 10px;border-top:1px solid #262b33;font-size:14px}
.meta{color:#8c96a5;font-size:12px;margin-left:8px}
.del{background:transparent;border:1px solid #483234;color:#e08688;border-radius:6px;padding:2px 8px;cursor:pointer;font-size:12px}
</style></head><body>
<div class="card">
<h1>ZeroBook 传书</h1>
<p class="sub">支持 TXT / EPUB / MOBI / AZW3 / PDF / FB2 / DOCX / RTF / HTML / MD / CBZ / CBR / ZIP / 7Z</p>
<div class="drop" id="drop">点击选择电子书或漫画，或把文件拖到这里<br><input id="f" type="file" multiple accept=".txt,.text,.md,.markdown,.rst,.log,.epub,.fb2,.zip,.html,.htm,.xhtml,.docx,.rtf,.pdf,.mobi,.azw,.azw3,.prc,.cbz,.cbr,.7z,.rar" style="display:none"></div>
<div id="msg"></div>
<ul id="list"></ul>
</div>
<script>
const drop=document.getElementById('drop'),inp=document.getElementById('f'),msg=document.getElementById('msg'),list=document.getElementById('list');
drop.onclick=()=>inp.click();
inp.onchange=()=>upload(inp.files);
['dragover','dragenter'].forEach(e=>drop.addEventListener(e,ev=>{ev.preventDefault();drop.classList.add('over')}));
['dragleave','drop'].forEach(e=>drop.addEventListener(e,ev=>{ev.preventDefault();drop.classList.remove('over')}));
drop.addEventListener('drop',ev=>upload(ev.dataTransfer.files));
async function upload(files){
  if(!files||!files.length)return;
  msg.textContent='正在上传 '+files.length+' 个文件...';
  const fd=new FormData();
  for(const f of files)fd.append('files',f);
  const r=await fetch('/api/upload',{method:'POST',body:fd});
  const j=await r.json();
  msg.textContent='已上传 '+j.saved+' 本，Zero 书架已自动刷新 ✓';
  inp.value='';
  refresh();
}
async function delBook(name){
  if(!confirm('确定删除 《'+name+'》 吗？'))return;
  await fetch('/api/delete?name='+encodeURIComponent(name),{method:'POST'});
  refresh();
}
async function refresh(){
  const r=await fetch('/api/books');
  const arr=await r.json()||[];
  list.innerHTML=arr.length?arr.map(function(b){var k=b.Key.replace(/'/g,"\\'");return '<li><span>'+b.Title+'<span class="meta">'+b.Format+' · '+(b.Size/1024).toFixed(1)+'KB</span></span><button class="del" onclick="delBook(\''+k+'\')">删除</button></li>';}).join(''):'<li style="color:#8c96a5">书架还是空的，快传一本吧</li>';
}
refresh();
</script></body></html>`
