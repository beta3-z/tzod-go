import struct,sys
src,dst=sys.argv[1:]
keep={b'wall_brick',b'wall_concrete',b'water',b'crate',b'respawn_point'}
b=open(src,'rb').read();p=0;out=bytearray();defs=[]
def u(f,n):
    global p
    v=struct.unpack_from(f,b,p)[0];p+=n;return v
def s():
    global p
    l=u('<H',2);v=b[p:p+l];p+=l;return v
while p+8<=len(b):
    st=p;t=b[p:p+4];p+=4;sz=u('<I',4);ok=True
    if t==b'attr':
        ty=u('<I',4);s()
        if ty==3:s()
        else:p+=4
    elif t==b'dfn:':
        c=s();n=u('<I',4);ps=[]
        for _ in range(n):
            ty=u('<I',4);s();ps.append(ty)
        defs.append((c,ps))
    elif t==b'obj:':
        c,ps=defs[u('<I',4)]
        for ty in ps:
            if ty==3:s()
            else:p+=4
        ok=c in keep
    if ok: out+=b[st:p]
open(dst,'wb').write(out)
