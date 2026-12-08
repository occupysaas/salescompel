import { crc32 } from "node:zlib";

/** A zip of stored (uncompressed) entries, which every reader accepts. */
export function storedZip(files: Record<string, string | Buffer>): Buffer {
  const parts: Buffer[] = [];
  const central: Buffer[] = [];
  let offset = 0;
  for (const [path, text] of Object.entries(files)) {
    const name = Buffer.from(path);
    const data = Buffer.isBuffer(text) ? text : Buffer.from(text);
    const sum = crc32(data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt32LE(sum, 14);
    local.writeUInt32LE(data.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(name.length, 26);
    const entry = Buffer.alloc(46);
    entry.writeUInt32LE(0x02014b50, 0);
    entry.writeUInt16LE(20, 4);
    entry.writeUInt16LE(20, 6);
    entry.writeUInt32LE(sum, 16);
    entry.writeUInt32LE(data.length, 20);
    entry.writeUInt32LE(data.length, 24);
    entry.writeUInt16LE(name.length, 28);
    entry.writeUInt32LE(offset, 42);
    parts.push(local, name, data);
    central.push(entry, name);
    offset += local.length + name.length + data.length;
  }
  const directory = Buffer.concat(central);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(central.length / 2, 8);
  end.writeUInt16LE(central.length / 2, 10);
  end.writeUInt32LE(directory.length, 12);
  end.writeUInt32LE(offset, 16);
  return Buffer.concat([...parts, directory, end]);
}

const NS = "http://soap.sforce.com/2006/04/metadata";
const HEAD = '<?xml version="1.0" encoding="UTF-8"?>\n';

export type Members = Record<string, string[]>;

export function packageXml(types: Members): string {
  const body = Object.entries(types)
    .map(
      ([name, members]) =>
        `<types>${members.map((m) => `<members>${m}</members>`).join("")}<name>${name}</name></types>`,
    )
    .join("");
  return `${HEAD}<Package xmlns="${NS}">${body}<version>65.0</version></Package>`;
}

/** A package that only deletes: an empty package.xml and destructiveChangesPost.xml. */
export function destructiveZip(types: Members): Buffer {
  return storedZip({
    "package.xml": packageXml({}),
    "destructiveChangesPost.xml": packageXml(types),
  });
}

/** A metadata-format zip from path to XML body, plus its package.xml. */
export function deployZip(
  types: Members,
  files: Record<string, string>,
): Buffer {
  return storedZip({ "package.xml": packageXml(types), ...files });
}

export function wrap(root: string, body: string): string {
  return `${HEAD}<${root} xmlns="${NS}">${body}</${root}>`;
}
