#!/usr/bin/env python3
"""Sample a real desktop UI or a TUI in a PTY against an empty local C service."""
import argparse
import json
import os
from pathlib import Path
import platform
import pty
import ctypes
import select
import socket
import statistics
import struct
import subprocess
import tempfile
import termios
import time
import fcntl

def sample(pid):
    fields=subprocess.check_output(['ps','-p',str(pid),'-o','rss=','-o','time='],text=True).split()
    t=0.
    for part in fields[1].split(':'):
        t=t*60+float(part)
    if platform.system()=='Linux':
        # Linux ps rounds CPU time to whole seconds; /proc exposes clock ticks.
        parts=Path(f'/proc/{pid}/stat').read_text().rsplit(')',1)[1].split()
        t=(int(parts[11])+int(parts[12]))/os.sysconf('SC_CLK_TCK')
    if platform.system()=='Darwin':
        # rusage_info_v2 (sys/resource.h). CPU fields use mach absolute ticks.
        usage=(ctypes.c_uint64*19)()
        if ctypes.CDLL('/usr/lib/libproc.dylib').proc_pid_rusage(pid,2,ctypes.byref(usage)):
            raise RuntimeError('proc_pid_rusage failed')
        ratio=(ctypes.c_uint32*2)()
        ctypes.CDLL(None).mach_timebase_info(ctypes.byref(ratio))
        t=(usage[2]+usage[3])*ratio[0]/ratio[1]/1e9
        charge=usage[9]/2**20
    else:
        pss=next(x for x in Path(f'/proc/{pid}/smaps_rollup').read_text().splitlines() if x.startswith('Pss:'))
        charge=int(pss.split()[1])/1024
    return int(fields[0])/1024,t,charge

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('--ui',type=Path,required=True)
    p.add_argument('--core',type=Path,required=True)
    p.add_argument('--seconds',type=int,default=120)
    p.add_argument('--tui',action='store_true')
    p.add_argument('--gateway',type=Path,help='isolated loopback gateway for connected-idle measurement')
    a=p.parse_args()
    with tempfile.TemporaryDirectory(prefix='fpui-',dir='/tmp') as tmp:
        path=Path(tmp);endpoint=str(path/'socket')
        env=dict(os.environ,FASTP2P_UI_SOCKET=endpoint,TERM='xterm-256color',XDG_STATE_HOME=tmp,XDG_CONFIG_HOME=tmp,HOME=tmp)
        master,slave=pty.openpty()
        fcntl.ioctl(slave,termios.TIOCSWINSZ,struct.pack('HHHH',40,112,0,0))
        ui=None;gateway=None
        if a.gateway:
            binary=a.gateway.resolve()
            with socket.socket() as listener:
                listener.bind(('127.0.0.1',0));port=listener.getsockname()[1]
            subprocess.run([binary,'init','-dir',path/'gw','-host','127.0.0.1','-listen','127.0.0.1'],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
            cfg=path/'gw/gateway.json';data=json.loads(cfg.read_text());data['port']=port;cfg.write_text(json.dumps(data))
            credentials=json.loads((path/'gw/client.json').read_text())
            credentials['network'].update(ServerPort=port,AutoPortMapping=False,UDPSTUNServers=[],TCPSTUNServers=[],TCPNatProbe='')
            (path/'profile').write_text(json.dumps(credentials));(path/'profile').chmod(0o600)
            gateway=subprocess.Popen([binary,'serve','-config',cfg],cwd=path,env=env,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        with (path/'core.log').open('wb') as log:
            core=subprocess.Popen([a.core.resolve(),'control','--config',path/'profile','--socket',endpoint],env=env,stdout=log,stderr=log)
            try:
                for _ in range(100):
                    if Path(endpoint).exists():break
                    if core.poll() is not None:raise RuntimeError('isolated core did not start')
                    time.sleep(.05)
                # Make this PTY the TUI's controlling terminal, also over SSH.
                def session():
                    os.setsid()
                    fcntl.ioctl(slave,termios.TIOCSCTTY,0)
                ui=subprocess.Popen([a.ui.resolve()],stdin=slave,stdout=slave,stderr=slave,env=env,
                                    cwd=tmp,preexec_fn=session)
                os.set_blocking(master,False)
                time.sleep(3)
                if ui.poll() is not None:
                    data=os.read(master,2000)
                    raise RuntimeError('UI exited: '+repr(data[:500]))
                def check_state():
                    with socket.socket(socket.AF_UNIX,socket.SOCK_STREAM) as client:
                        client.settimeout(4);client.connect(endpoint);client.sendall(b'{"op":"status"}\n')
                        return json.loads(client.makefile('rb').readline())['status']['state']
                expected='online' if a.gateway else 'stopped'
                limit=time.monotonic()+35
                while check_state()!=expected:
                    if time.monotonic()>limit:raise RuntimeError('expected service state not reached')
                    time.sleep(.25)
                # The service exposes only an aggregate subscriber count to status requests.
                with socket.socket(socket.AF_UNIX,socket.SOCK_STREAM) as c:
                    c.settimeout(4);c.connect(endpoint);c.sendall(b'{"op":"status"}\n')
                    status=json.loads(c.makefile('rb').readline())
                    if status.get('watchers',0)<1:raise RuntimeError('UI did not subscribe to isolated core')
                pids={'ui':ui.pid,'service':core.pid}
                first={k:sample(v)[1] for k,v in pids.items()};rss={k:[] for k in pids};charge={k:[] for k in pids}
                start=time.monotonic()
                while time.monotonic()-start<a.seconds:
                    time.sleep(1)
                    if select.select([master],[],[],0)[0]:os.read(master,65536)
                    for k,v in pids.items():
                        r,_,m=sample(v);rss[k].append(r);charge[k].append(m)
                elapsed=time.monotonic()-start
                if check_state()!=expected:raise RuntimeError('service state changed during benchmark')
                print(json.dumps(dict(state=expected,os=platform.system(),arch=platform.machine(),mode='tui' if a.tui else 'tray',
                    elapsed=round(elapsed,2),metrics={k:dict(rss_median_mib=round(statistics.median(rss[k]),2),
                    charged_median_mib=round(statistics.median(charge[k]),2),cpu_percent_one_core=round(100*(sample(v)[1]-first[k])/elapsed,4)) for k,v in pids.items()})),flush=True)
            finally:
                for proc in (ui,core,gateway):
                    if proc and proc.poll() is None:
                        proc.terminate()
                        try:proc.wait(4)
                        except subprocess.TimeoutExpired:proc.kill();proc.wait()
                os.close(master);os.close(slave)
if __name__=='__main__':main()
