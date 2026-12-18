"""Generate secrets on the dedicated host; no edits to DNS, firewalls or active services."""
import argparse, ipaddress, re, secrets, os
from pathlib import Path
p=argparse.ArgumentParser()
p.add_argument('domain')
p.add_argument('ip',type=ipaddress.IPv4Address,help='public IPv4 of the relay')
p.add_argument('--bind',type=ipaddress.IPv4Address,help='only for a server behind one-to-one NAT')
p.add_argument('--capacity',type=int,default=2_000_000,help='total TURN bandwidth allocation budget, bytes per second')
p.add_argument('--allocations',type=int,default=150,help='total TURN allocations, including allocations during ICE restart')
a=p.parse_args()
if not 1<=a.allocations<=150:p.error('choose 1 to 150 allocations')
if not a.ip.is_global or a.ip.is_multicast:p.error('a globally routable IPv4 is required')
if a.capacity<256000:p.error('capacity must allow at least one 256000 B/s allocation')
if not re.fullmatch(r'(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}',a.domain):
    p.error('expected DNS name only')
dest=Path(__file__).resolve().parents[1]/'.local/deploy'
dest.mkdir(mode=0o700,parents=True,exist_ok=True)
os.umask(0o077)
key=dest/'turn.key'
if not key.exists():
    with key.open('x') as f:f.write(secrets.token_hex(32))
secret=key.read_text().strip()
if not re.fullmatch('[a-f0-9]{64}',secret):raise SystemExit('Invalid local TURN secret')
domain=a.domain
addr=a.bind or a.ip
external=f'{a.ip}/{addr}' if a.bind else str(a.ip)
(dest/'domain.env').write_text(f'ROOM_DOMAIN={domain}\n')
(dest/'ice.env').write_text(f'TURN_TTL=2h\nSTUN_URL=stun:{domain}:3478\nTURN_URLS=turn:{domain}:3478?transport=udp,turn:{domain}:3478?transport=tcp\nTURN_SECRET={secret}\n')
cfg=dest/'turnserver.conf'
cfg.write_text(f"""listening-port=3478
listening-ip={addr}
relay-ip={addr}
external-ip={external}
min-port=49170
max-port=49369
fingerprint
realm={domain}
use-auth-secret
static-auth-secret={secret}
no-cli
no-tls
no-dtls
no-multicast-peers
no-tcp-relay
no-software-attribute
user-quota=4
total-quota={a.allocations}
max-bps=256000
bps-capacity={a.capacity}
pidfile=/tmp/turn.pid
log-file=stdout
simple-log
denied-peer-ip=0.0.0.0-0.255.255.255
denied-peer-ip=10.0.0.0-10.255.255.255
denied-peer-ip=100.64.0.0-100.127.255.255
denied-peer-ip=127.0.0.0-127.255.255.255
denied-peer-ip=169.254.0.0-169.254.255.255
denied-peer-ip=172.16.0.0-172.31.255.255
denied-peer-ip=192.168.0.0-192.168.255.255
denied-peer-ip=224.0.0.0-255.255.255.255
""")
# Only the container mounts this individual file. The parent directory is owner-only.
dest.chmod(0o700)
cfg.chmod(0o644)
print('WSS endpoint: wss://'+domain+'/signal')

