"""Offline directory operator. No invitation text or bearer is logged."""
import argparse, os, re, secrets
from pathlib import Path
p=argparse.ArgumentParser()
p.add_argument('directory',type=Path)
p.add_argument('command',choices=['init','rotate','list','revoke'])
p.add_argument('id',nargs='?')
a=p.parse_args(); root=a.directory.resolve();grants=root/'grants'
os.umask(0o077)
if a.command=='init':
    root.mkdir(mode=0o700,parents=True,exist_ok=True)
    grants.mkdir(mode=0o700,exist_ok=True)
    with (root/'invite').open('x') as f:f.write(secrets.token_urlsafe(24)+'\n')
elif not (root/'invite').is_file():p.error('missing invite')
elif a.command=='rotate':
    with (root/'invite.next').open('x') as f:f.write(secrets.token_urlsafe(24)+'\n')
    (root/'invite.next').replace(root/'invite')
else:
    valid=[x for x in grants.iterdir() if re.fullmatch('[0-9a-f]{32}',x.name) and x.is_file() and not x.is_symlink()]
    if a.command=='list':
        for x in valid:print(x.name,x.read_text().strip())
    else:
        if not a.id or len(a.id)<10:p.error('need at least 10 identifier characters')
        matches=[x for x in valid if x.name.startswith(a.id)]
        if len(matches)!=1:p.error('unknown or ambiguous device')
        (root/'revoked').mkdir(mode=0o700,exist_ok=True)
        matches[0].rename(root/'revoked'/matches[0].name)
        print('Grant revoked.')
if a.command in ['init','rotate']:print('Private invitation file ready. Share only through a trusted channel.')

