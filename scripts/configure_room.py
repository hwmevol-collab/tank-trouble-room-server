"""Generate a lab trust bundle or a portable TT1 configuration code. Local private key stays outside source packages."""
from pathlib import Path
import argparse,datetime as dt,ipaddress,json
from urllib.parse import urlsplit
root=Path(__file__).resolve().parents[1]
p=argparse.ArgumentParser()
group=p.add_mutually_exclusive_group(required=True)
group.add_argument('--local')
group.add_argument('--url')
a=p.parse_args()
import base64
pin=''
if a.local:
    from cryptography import x509
    from cryptography.hazmat.primitives import serialization as ser,hashes
    from cryptography.hazmat.primitives.asymmetric import ec
    ip=ipaddress.IPv4Address(a.local)
    if not ip.is_private:raise SystemExit('private IP required')
    d=root/'.local'/str(ip)
    d.mkdir(parents=True,exist_ok=True)
    if not (d/'cert.pem').exists():
        now=dt.datetime.now(dt.timezone.utc)
        def cert(name,key,issuer,sign,ca):
            sub=x509.Name([x509.NameAttribute(x509.NameOID.COMMON_NAME,name)])
            b=x509.CertificateBuilder().subject_name(sub).issuer_name(issuer or sub).public_key(key.public_key()).serial_number(x509.random_serial_number()).not_valid_before(now-dt.timedelta(days=2)).not_valid_after(now+dt.timedelta(days=360)).add_extension(x509.BasicConstraints(ca=ca,path_length=0 if ca else None),True)
            if not ca:
                b=b.add_extension(x509.SubjectAlternativeName([x509.IPAddress(ip),x509.IPAddress(ipaddress.ip_address('127.0.0.1'))]),False).add_extension(x509.ExtendedKeyUsage([x509.ExtendedKeyUsageOID.SERVER_AUTH]),False)
            return b.sign(sign,hashes.SHA256())
        signer=ec.generate_private_key(ec.SECP256R1())
        ca=cert('Arena local development',signer,None,signer,True)
        key=ec.generate_private_key(ec.SECP256R1())
        leaf=cert(str(ip),key,ca.subject,signer,False)
        (d/'key.pem').write_bytes(key.private_bytes(ser.Encoding.PEM,ser.PrivateFormat.PKCS8,ser.NoEncryption()))
        (d/'ca.pem').write_bytes(ca.public_bytes(ser.Encoding.PEM))
        (d/'cert.pem').write_bytes(leaf.public_bytes(ser.Encoding.PEM))
    xml=d/'network_security_config.xml'
    pin=(d/'cert.pem').read_text()
    url=f'wss://{ip}:8787/signal'
    trust=f'<domain-config><domain>{ip}</domain><trust-anchors><certificates src="@raw/arena_ca"/></trust-anchors></domain-config>'
else:
    u=urlsplit(a.url)
    if u.scheme!='wss' or not u.hostname or u.username or u.password or u.query or u.fragment or u.path!='/signal':raise SystemExit('Expected wss://your-host/signal')
    url=a.url
    data=json.dumps([u.hostname,url],separators=(',',':')).encode()
    print('TT1:'+base64.urlsafe_b64encode(data).decode().rstrip('='))
    raise SystemExit(0)
xml.write_text(f'<network-security-config><base-config cleartextTrafficPermitted="false"/>{trust}</network-security-config>\n')
(d/'service.json').write_text(json.dumps(dict(url=url,pin=pin),indent=2)+'\n')
print(url)

