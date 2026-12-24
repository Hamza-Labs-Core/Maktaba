// What the submit page reads from the developer's own files, in the browser, before anything is
// sent: the package's sha256 and size, and its id, version and signature from the head of the
// .mkplugin (a zstd tar whose first entries are manifest.toml, files.json and
// signatures/developer.sig: 54.01 §1). The store checks all of it again.
import { Decompress } from "fzstd";
import { parse } from "smol-toml";

export const PACKAGE_MAX = 50 << 20;
export const SOURCE_MAX = 200 << 20;
/** The head is far smaller; a file that does not show it within this is not read further. */
const HEAD_MAX = 4 << 20;

export interface PackageHead {
  id: string;
  version: string;
  /** signatures/developer.sig is there (whose it is, the store checks) */
  signed: boolean;
  /** the manifest's Maktaba range has an upper bound, which the store asks for (C3) */
  bounded: boolean;
}

/** The first entries of a tar, as far as buf shows them (the last one's body may be cut). */
function entries(buf: Uint8Array): { name: string; body: Uint8Array }[] {
  const out: { name: string; body: Uint8Array }[] = [];
  const text = (from: number, n: number) => new TextDecoder().decode(buf.subarray(from, from + n)).replace(/\0.*$/s, "");
  for (let at = 0; at + 512 <= buf.length && buf[at] !== 0; ) {
    const size = parseInt(text(at + 124, 12).trim(), 8);
    if (!Number.isFinite(size)) break;
    out.push({ name: text(at, 100), body: buf.subarray(at + 512, at + 512 + size) });
    at += 512 + Math.ceil(size / 512) * 512;
  }
  return out;
}

/** The package's head, or null when the file is not a package this can read. */
export async function readHead(file: Blob): Promise<PackageHead | null> {
  const chunks: Uint8Array[] = [];
  let size = 0;
  const unzip = new Decompress((c) => {
    chunks.push(c.slice());
    size += c.length;
  });
  const step = 256 << 10;
  try {
    for (let at = 0; at < file.size && size < HEAD_MAX; at += step) {
      unzip.push(new Uint8Array(await file.slice(at, at + step).arrayBuffer()), at + step >= file.size);
      const buf = new Uint8Array(size);
      let n = 0;
      for (const c of chunks) {
        buf.set(c, n);
        n += c.length;
      }
      const head = entries(buf);
      // the signature is the third entry of a signed package: three are enough to know
      if (head.length < 3 && at + step < file.size) continue;
      const manifest = head.find((e) => e.name === "manifest.toml");
      if (!manifest) return null;
      const m = parse(new TextDecoder().decode(manifest.body)) as Record<string, unknown>;
      if (typeof m.id !== "string" || typeof m.version !== "string") return null;
      return {
        id: m.id,
        version: m.version,
        signed: head.slice(0, 3).some((e) => e.name === "signatures/developer.sig"),
        bounded: String(m.maktaba ?? "").includes("<"),
      };
    }
  } catch {
    // not zstd, a damaged tar, a manifest that is not TOML
  }
  return null;
}

export async function sha256(file: Blob): Promise<string> {
  const d = await crypto.subtle.digest("SHA-256", await file.arrayBuffer());
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

/** Whether the file starts as an archive the store's runner opens: zstd, gzip or a plain tar. */
export async function isSourceArchive(file: Blob): Promise<boolean> {
  const b = new Uint8Array(await file.slice(0, 512).arrayBuffer());
  const starts = (...m: number[]) => m.every((x, i) => b[i] === x);
  return starts(0x28, 0xb5, 0x2f, 0xfd) || starts(0x1f, 0x8b) || new TextDecoder().decode(b.subarray(257, 262)) === "ustar";
}

/** PUTs a file to a presigned URL, telling how far it is (0 to 1): fetch reports no upload progress. */
export function putFile(url: string, file: Blob, progress: (part: number) => void): Promise<void> {
  return new Promise((done, fail) => {
    const x = new XMLHttpRequest();
    x.open("PUT", url);
    // the one header besides the browser's own: the bucket's CORS rule allows it
    x.setRequestHeader("Content-Type", "application/octet-stream");
    x.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) progress(e.loaded / e.total);
    };
    x.onload = () => (x.status >= 200 && x.status < 300 ? (progress(1), done()) : fail(new Error(`upload answered ${x.status}`)));
    x.onerror = () => fail(new Error("upload failed"));
    x.onabort = x.onerror;
    x.send(file);
  });
}
