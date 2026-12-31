'use strict';

const scenario = process.argv[2];
const addonPath = process.argv[3];
if (!scenario || !addonPath) {
  process.exit(64);
}
const addon = require(addonPath);

async function main() {
  if (scenario === 'sync-view') {
    const empty = addon.checksum(Buffer.alloc(0)).toString(16);
    const backing = Buffer.from([0xaa, 0xbb, 0x10, 0x21, 0x32, 0x43, 0x54, 0x65, 0x76, 0x87, 0xcc, 0xdd]);
    const sub = new Uint8Array(backing.buffer, backing.byteOffset + 2, 8);
    const pre = addon.checksum(sub).toString(16);
    const xorRet = addon.xorInplace(sub, 0x5a).toString(16);
    const post = addon.checksum(sub).toString(16);
    const guardsOk = (backing[0] === 0xaa && backing[1] === 0xbb && backing[10] === 0xcc && backing[11] === 0xdd) ? 1 : 0;
    let typeRejected = 0;
    try {
      addon.checksum(new Uint16Array([1, 2, 3]));
    } catch (_) {
      typeRejected = 1;
    }
    process.stdout.write(JSON.stringify({ empty, pre, xor_ret: xorRet, post, guards_ok: guardsOk, type_rejected: typeRejected }) + '\n');
    return;
  }

  if (scenario === 'traps') {
    let threw = 0;
    try {
      addon.div(100, 0);
    } catch (_) {
      threw = 1;
    }
    const rec = addon.div(84, 7);
    process.stdout.write(JSON.stringify({ threw, rec }) + '\n');
    return;
  }

  if (scenario === 'async-copy') {
    const orig = Buffer.from('0123456789abcdef0123456789abcdef', 'utf8');
    const promises = [];
    for (let i = 0; i < 16; i++) {
      const buf = Buffer.from(orig);
      const p = addon.checksumAsync(buf);
      // Immediately mutate source buffer after queueing async work; snapshot must preserve original bytes.
      buf.fill(0xff);
      promises.push(p);
    }
    const results = await Promise.all(promises);
    const hexes = results.map((x) => x.toString(16));
    const allSame = hexes.every((h) => h === hexes[0]) ? 1 : 0;
    process.stdout.write(JSON.stringify({ count: hexes.length, all_same: allSame, first: hexes[0] }) + '\n');
    return;
  }

  if (scenario === 'workers') {
    const { Worker } = require('worker_threads');
    const workerSrc = `
      const { parentPort, workerData } = require('worker_threads');
      const addon = require(workerData.addonPath);
      const buf = Buffer.from('foobar', 'utf8');
      const h = addon.checksum(buf).toString(16);
      let threw = 0;
      try { addon.div(10, 0); } catch (_) { threw = 1; }
      const rec = addon.div(42, 6);
      parentPort.postMessage({ h, threw, rec });
    `;
    let okCount = 0;
    let firstHash = '';
    for (let round = 0; round < 6; round++) {
      const res = await new Promise((resolve, reject) => {
        const w = new Worker(workerSrc, { eval: true, workerData: { addonPath } });
        let msg = null;
        w.on('message', (m) => { msg = m; });
        w.on('error', reject);
        w.on('exit', (code) => {
          if (code !== 0 || !msg) reject(new Error('worker exit ' + code));
          else resolve(msg);
        });
      });
      if (!firstHash) firstHash = res.h;
      if (res.h === firstHash && res.threw === 1 && res.rec === 7) okCount++;
    }
    process.stdout.write(JSON.stringify({ rounds: 6, ok_count: okCount, hash: firstHash }) + '\n');
    return;
  }

  process.exit(64);
}

main().catch((err) => {
  process.stderr.write(String(err && err.stack ? err.stack : err) + '\n');
  process.exit(1);
});
