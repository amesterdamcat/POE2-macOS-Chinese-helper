# 把 FMOD bank 里的 FSB5 Vorbis 音频还原成 .ogg（只读游戏文件）。
# 用法: python3 -I fsb2ogg.py codebooks.h  file.bank  outdir  [--list]
import sys, os, re, struct

FREQ = {1: 8000, 2: 11000, 3: 11025, 4: 16000, 5: 22050, 6: 24000, 7: 32000, 8: 44100, 9: 48000}


def load_codebooks(h):
    t = open(h).read()
    out = {}
    for m in re.finditer(r"static const uint8_t vcb_([0-9a-f]{8})\[\] = \{(.*?)\};", t, re.S):
        out[int(m.group(1), 16)] = bytes(int(x, 16) for x in re.findall(r"0x([0-9a-f]{2})", m.group(2)))
    return out


class Bits:
    def __init__(self, b): self.b, self.p = b, 0
    def r(self, n):
        v = 0
        for i in range(n):
            byte = self.b[self.p >> 3]
            v |= ((byte >> (self.p & 7)) & 1) << i
            self.p += 1
        return v


def ilog(x):
    n = 0
    while x: n += 1; x >>= 1
    return n


def setup_modes(setup, channels):
    """解析 Vorbis setup header，返回各 mode 的 blockflag。"""
    b = Bits(setup); b.p = 7 * 8
    for _ in range(b.r(8) + 1):  # codebooks
        assert b.r(24) == 0x564342, "bad codebook sync"
        dims, entries, ordered = b.r(16), b.r(24), b.r(1)
        if not ordered:
            sparse = b.r(1)
            for _ in range(entries):
                if not sparse or b.r(1): b.r(5)
        else:
            b.r(5); cur = 0
            while cur < entries: cur += b.r(ilog(entries - cur))
        lt = b.r(4)
        if lt in (1, 2):
            b.r(32); b.r(32); vb = b.r(4) + 1; b.r(1)
            if lt == 1:
                r = 0
                while (r + 1) ** dims <= entries: r += 1
                n = r
            else:
                n = entries * dims
            b.r(n * vb) if n * vb <= 64 else [b.r(vb) for _ in range(n)]
    for _ in range(b.r(6) + 1): b.r(16)  # time
    for _ in range(b.r(6) + 1):  # floors
        ft = b.r(16)
        if ft == 0:
            b.r(8); b.r(16); b.r(16); b.r(6); b.r(8)
            for _ in range(b.r(4) + 1): b.r(8)
        else:
            parts = b.r(5); pcl = [b.r(4) for _ in range(parts)]
            mx = max(pcl) + 1 if pcl else 0; cdim = []
            for _ in range(mx):
                cdim.append(b.r(3) + 1); sc = b.r(2)
                if sc: b.r(8)
                for _ in range(1 << sc): b.r(8)
            b.r(2); rb = b.r(4)
            for c in pcl:
                for _ in range(cdim[c]): b.r(rb)
    for _ in range(b.r(6) + 1):  # residues
        b.r(16); b.r(24); b.r(24); b.r(24); cls = b.r(6) + 1; b.r(8)
        casc = []
        for _ in range(cls):
            lo = b.r(3); hi = b.r(5) if b.r(1) else 0; casc.append(hi * 8 + lo)
        for c in casc:
            for j in range(8):
                if c & (1 << j): b.r(8)
    for _ in range(b.r(6) + 1):  # mappings
        b.r(16); subs = b.r(4) + 1 if b.r(1) else 1
        if b.r(1):
            for _ in range(b.r(8) + 1): b.r(ilog(channels - 1)); b.r(ilog(channels - 1))
        b.r(2)
        if subs > 1:
            for _ in range(channels): b.r(4)
        for _ in range(subs): b.r(8); b.r(8); b.r(8)
    modes = []
    for _ in range(b.r(6) + 1):
        modes.append(b.r(1)); b.r(16); b.r(16); b.r(8)
    return modes


CRC = []
for i in range(256):
    r = i << 24
    for _ in range(8): r = ((r << 1) ^ 0x04C11DB7) if r & 0x80000000 else (r << 1)
    CRC.append(r & 0xFFFFFFFF)


def ogg_crc(d):
    c = 0
    for x in d: c = ((c << 8) & 0xFFFFFFFF) ^ CRC[((c >> 24) & 0xFF) ^ x]
    return c


def page(packet, gran, serial, seq, flags):
    segs = []
    n = len(packet)
    while n >= 255: segs.append(255); n -= 255
    segs.append(n)
    h = struct.pack("<4sBBqIIIB", b"OggS", 0, flags, gran, serial, seq, 0, len(segs)) + bytes(segs)
    p = bytearray(h + packet)
    struct.pack_into("<I", p, 22, ogg_crc(p))
    return bytes(p)


def parse_fsb(b):
    i = b.find(b"FSB5")
    ver, ns, shs, nts, ds, mode = struct.unpack_from("<IIIIII", b, i + 4)
    assert mode == 15, "not vorbis"
    hs = 60 if ver == 1 else 64
    p = i + hs; samples = []
    for _ in range(ns):
        raw = struct.unpack_from("<Q", b, p)[0]; p += 8
        s = dict(nxt=raw & 1, freq=FREQ.get((raw >> 1) & 0xF, 44100), ch=((raw >> 5) & 1) + 1,
                 off=((raw >> 6) & 0x0FFFFFFF) * 16, n=(raw >> 34) & 0x3FFFFFFF)
        nxt = s.pop("nxt")
        while nxt:
            c = struct.unpack_from("<I", b, p)[0]; p += 4
            nxt, size, typ = c & 1, (c >> 1) & 0xFFFFFF, (c >> 25) & 0x7F
            d = b[p:p + size]; p += size
            if typ == 1: s["ch"] = d[0]
            elif typ == 2: s["freq"] = struct.unpack_from("<I", d)[0]
            elif typ == 11: s["crc"] = struct.unpack_from("<I", d)[0]
        samples.append(s)
    names = []
    nt = i + hs + shs
    for k in range(ns):
        if nts:
            o = struct.unpack_from("<I", b, nt + 4 * k)[0]
            e = b.index(b"\0", nt + o); names.append(b[nt + o:e].decode("utf-8", "replace"))
        else:
            names.append("sample%03d" % k)
    data = nt + nts
    for k, s in enumerate(samples):
        end = samples[k + 1]["off"] if k + 1 < ns else ds
        s["data"] = b[data + s["off"]:data + end]; s["name"] = names[k]
    return samples


def to_ogg(s, books):
    setup = books[s["crc"]]
    ch, rate = s["ch"], s["freq"]
    ident = b"\x01vorbis" + struct.pack("<IBIiiiBB", 0, ch, rate, 0, 0, 0, 0xB8, 1)
    vendor = b"poe2zh"
    comment = b"\x03vorbis" + struct.pack("<I", len(vendor)) + vendor + struct.pack("<I", 0) + b"\x01"
    modes = setup_modes(setup, ch); mb = ilog(len(modes) - 1)
    serial = 0x504F4532; out = [page(ident, 0, serial, 0, 2), page(comment, 0, serial, 1, 0), page(setup, 0, serial, 2, 0)]
    d = s["data"]; p = 0; gran = 0; prev = None; seq = 3; pkts = []
    while p + 2 <= len(d):
        n = struct.unpack_from("<H", d, p)[0]; p += 2
        if n == 0: break
        pk = d[p:p + n]; p += n
        bb = Bits(pk); bb.r(1); bs = 2048 if modes[bb.r(mb)] else 256
        if prev is not None: gran += prev // 4 + bs // 4
        prev = bs; pkts.append((pk, gran))
    for j, (pk, g) in enumerate(pkts):
        last = j == len(pkts) - 1
        out.append(page(pk, min(g, s["n"]) if last else g, serial, seq, 4 if last else 0)); seq += 1
    return b"".join(out)


if __name__ == "__main__":
    books = load_codebooks(sys.argv[1])
    ss = parse_fsb(open(sys.argv[2], "rb").read())
    os.makedirs(sys.argv[3], exist_ok=True)
    for k, s in enumerate(ss):
        dur = s["n"] / s["freq"]
        if "--list" in sys.argv:
            print("%3d %-50s %5.2fs %dch %d" % (k, s["name"], dur, s["ch"], s["freq"])); continue
        safe = re.sub(r"[^A-Za-z0-9_.-]", "_", s["name"]) or "s%03d" % k
        open(os.path.join(sys.argv[3], "%03d_%s.ogg" % (k, safe)), "wb").write(to_ogg(s, books))
    print("done", len(ss))
