"""Small threaded HTTP/SSE server for the mock-only MRTA AI demo."""
from __future__ import annotations
import json, os, sys, time, uuid
import socket, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse

HERE=Path(__file__).resolve().parent
if str(HERE) not in sys.path: sys.path.insert(0,str(HERE))
from agent import MODEL, answer, load_env, llm_configured
from tools import DB_PATH, search_docs, query_sql, list_tables
load_env()
PORT=int(os.environ.get('PORT','8787'))
BIND_HOST=os.environ.get('BIND_HOST','')
SESSIONS={}
USAGE={}

class Handler(BaseHTTPRequestHandler):
    server_version='MRTA-AI-Demo/1.0'
    def log_message(self,fmt,*args): print('%s - %s'%(self.address_string(),fmt%args),flush=True)
    def send_headers(self,status=200,content='application/json; charset=utf-8'):
        self.send_response(status); self.send_header('Content-Type',content); self.send_header('Access-Control-Allow-Origin','http://localhost:5173'); self.send_header('Vary','Origin'); self.send_header('Access-Control-Allow-Headers','Content-Type, X-Demo-Role, Accept'); self.send_header('Access-Control-Allow-Methods','GET, POST, OPTIONS'); self.end_headers()
    def do_OPTIONS(self): self.send_headers(204)
    def do_GET(self):
        path=urlparse(self.path).path
        if path=='/health':
            body={
                'status':'ok' if DB_PATH.exists() else 'down',
                'db':'ok' if DB_PATH.exists() else 'down',
                'model':MODEL,
                'llm_configured':llm_configured(),
            }
            self.send_headers(200 if DB_PATH.exists() else 503,'application/json; charset=utf-8')
            self.wfile.write(json.dumps(body,ensure_ascii=False).encode('utf-8')); return
        if path=='/':
            body={'service':'MRTA AI demo','model':MODEL,'endpoints':[
                'POST /v1/ai/sessions',
                'POST /v1/ai/sessions/{sessionId}/messages (SSE)',
                'GET /v1/ai/quota'
            ]}
            self.send_headers(200,'application/json; charset=utf-8')
            self.wfile.write(json.dumps(body,ensure_ascii=False).encode('utf-8')); return
        if path=='/v1/ai/quota':
            self.send_headers(); self.wfile.write(json.dumps({'questions_used':sum(USAGE.values()),'questions_limit':50}).encode()); return
        self.send_headers(404); self.wfile.write(json.dumps({'type':'about:blank','title':'Not found','status':404}).encode())
    def read_json(self):
        length=min(int(self.headers.get('Content-Length','0')),100000)
        raw=self.rfile.read(length)
        return json.loads(raw or b'{}')
    def do_POST(self):
        path=urlparse(self.path).path
        if path=='/v1/ai/sessions':
            try: data=self.read_json()
            except Exception: data={}
            sid=str(uuid.uuid4()); SESSIONS[sid]={'title':data.get('title') or 'แชตใหม่','history':[]}
            self.send_headers(201); self.wfile.write(json.dumps({'id':sid,'title':SESSIONS[sid]['title'],'model':MODEL},ensure_ascii=False).encode()); return
        prefix='/v1/ai/sessions/'; suffix='/messages'
        if path.startswith(prefix) and path.endswith(suffix):
            sid=path[len(prefix):-len(suffix)].strip('/')
            if sid not in SESSIONS: self.send_headers(404); self.wfile.write(b'{"status":404,"title":"Session not found"}'); return
            try: data=self.read_json(); question=str(data.get('content','')).strip()
            except Exception: question=''
            if not question or len(question)>4000: self.send_headers(422); self.wfile.write(b'{"status":422,"title":"content is required"}'); return
            role=self.headers.get('X-Demo-Role','viewer').lower()
            if role=='data_owner': role='analyst'
            if role not in ('viewer','analyst','admin'): role='viewer'
            session=SESSIONS[sid]
            if session.get('role')!=role:
                # A role switch starts a clean context so higher-role answers
                # from earlier turns are never replayed to a lower-role prompt.
                session['history']=[]
                session['role']=role
            USAGE[role]=USAGE.get(role,0)+1
            message_id=str(uuid.uuid4()); start=time.perf_counter()
            self.send_headers(200,'text/event-stream; charset=utf-8')
            self.wfile.write(b'')
            def emit(event,payload):
                frame=f"event: {event}\ndata: {json.dumps(payload,ensure_ascii=False,separators=(',',':'))}\n\n".encode('utf-8')
                self.wfile.write(frame); self.wfile.flush()
            try:
                emit('meta',{'message_id':message_id,'model':MODEL})
                response_text=[]
                def on_event(event,payload):
                    emit(event,payload)
                    if event=='token': response_text.append(payload.get('text',''))
                result=answer(question,role,session['history'],on_event)
                emit('done',{'usage':result.get('usage',{}),'latency_ms':round((time.perf_counter()-start)*1000)})
                session['history'] += [{'role':'user','content':question},{'role':'assistant','content':''.join(response_text)}]
                session['history']=session['history'][-6:]
            except (BrokenPipeError,ConnectionResetError):
                return
            except Exception as exc:
                try: emit('error',{'type':'about:blank','title':'AI request failed','status':500,'detail':str(exc)[:500]})
                except (BrokenPipeError,ConnectionResetError): pass
            return
        self.send_headers(404); self.wfile.write(b'{"status":404,"title":"Not found"}')

if __name__=='__main__':
    if BIND_HOST:
        print(f'MRTA AI agent listening on http://{BIND_HOST}:{PORT}',flush=True)
        ThreadingHTTPServer((BIND_HOST,PORT),Handler).serve_forever()
    print(f'MRTA AI demo listening on http://localhost:{PORT}',flush=True)
    # Browsers may resolve localhost to either ::1 or 127.0.0.1.
    servers=[]
    try:
        servers.append(ThreadingHTTPServer(('127.0.0.1',PORT),Handler))
    except OSError as exc:
        print(f'IPv4 localhost listener unavailable: {exc}',flush=True)
    class IPv6LoopbackServer(ThreadingHTTPServer):
        address_family=socket.AF_INET6
        def server_bind(self):
            self.socket.setsockopt(socket.IPPROTO_IPV6,socket.IPV6_V6ONLY,1)
            super().server_bind()
    try:
        ipv6=IPv6LoopbackServer(('::1',PORT),Handler)
        servers.append(ipv6)
    except OSError as exc:
        print(f'IPv6 localhost listener unavailable: {exc}',flush=True)
    if not servers: raise SystemExit(f'Port {PORT} is already in use on localhost')
    for server in servers[1:]:
        threading.Thread(target=server.serve_forever,daemon=True).start()
    servers[0].serve_forever()
