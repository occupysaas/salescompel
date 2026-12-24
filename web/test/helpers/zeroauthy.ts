import { execFileSync } from 'node:child_process';
import { chmodSync, copyFileSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { request } from 'node:https';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

// 1.0.0-rc.3.4, the version behind sales-auth.authrizer.com.
export const ZEROAUTHY_IMAGE = 'ghcr.io/occupysaas/zeroauthy:1.0.0-rc.3.4@sha256:dfeff2297dad9e659fd30ddeb31ff0b17c9c9d5fe288330664ed4e46d3ded933';
export interface Person { email: string; password: string; verified: boolean }
export interface Zeroauthy { issuer: string; stop(): void }

/**
 * Starts a zeroauthy with one tenant, one client and these people, all in
 * memory. It answers on 127.0.0.1 while SalesCompel answers on localhost: to a
 * browser these are two sites, as they are in a real deployment.
 */
export async function startZeroauthy(options: {
  name: string; port: number; cert: string; key: string; clientId: string; secret: string; callback: string; people: Person[];
}): Promise<Zeroauthy> {
  const host = `127.0.0.1:${options.port}`;
  const dir = mkdtempSync(join(tmpdir(), 'zeroauthy-'));
  // The container's user reads these. The key is the run's own, for localhost.
  chmodSync(dir, 0o755);
  copyFileSync(options.cert, join(dir, 'cert.pem'));
  copyFileSync(options.key, join(dir, 'key.pem'));
  writeFileSync(join(dir, 'seed.yaml'), JSON.stringify({
    tenants: [{
      name: 'salescompel', friendly_name: 'SalesCompel', domains: [host],
      default_directory: 'people', skip_non_verifiable_callback_uri_confirmation_prompt: true,
      clients: [{
        client_id: options.clientId, name: 'SalesCompel', app_type: 'regular_web', client_secret: options.secret,
        token_endpoint_auth_method: 'client_secret_post', grant_types: ['authorization_code'], callbacks: [options.callback],
      }],
      connections: [{ name: 'people', enabled_clients: [options.clientId] }],
      users: options.people.map(p => ({ connection: 'people', email: p.email, password: p.password, email_verified: p.verified })),
    }],
  }));
  for (const file of ['cert.pem', 'key.pem', 'seed.yaml']) chmodSync(join(dir, file), 0o644);
  const docker = (args: string[]) => execFileSync('docker', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });
  const stop = () => {
    try { docker(['rm', '-f', options.name]); } finally { rmSync(dir, { recursive: true, force: true }); }
  };
  try {
    // On the host's network: Docker adds a network interface for any other, and
    // Chromium then aborts the page it is loading (ERR_NETWORK_CHANGED).
    docker(['run', '-d', '--name', options.name, '--network', 'host', '-v', `${dir}:/run/test:ro`,
      '-e', `ZEROAUTHY_SERVER__LISTEN=${host}`, '-e', `ZEROAUTHY_SERVER__SYSTEM_HOST=system.localhost:${options.port}`,
      '-e', 'ZEROAUTHY_SERVER__TLS_CERT_FILE=/run/test/cert.pem', '-e', 'ZEROAUTHY_SERVER__TLS_KEY_FILE=/run/test/key.pem',
      '-e', 'ZEROAUTHY_STORAGE__DSN=memory://', '-e', 'ZEROAUTHY_SEED=/run/test/seed.yaml', '-e', 'ZEROAUTHY_EMAIL__DRIVER=log',
      ZEROAUTHY_IMAGE]);
    const ca = readFileSync(options.cert);
    const deadline = Date.now() + 60000;
    while (!await ready(options.port, ca)) {
      if (Date.now() > deadline) throw new Error('zeroauthy did not start:\n' + docker(['logs', '--tail', '20', options.name]));
      await new Promise(resolve => setTimeout(resolve, 250));
    }
    return { issuer: `https://${host}/`, stop };
  } catch (error) {
    stop();
    throw error;
  }
}

const ready = (port: number, ca: Buffer) => new Promise<boolean>(resolve => {
  const req = request({ host: '127.0.0.1', port, path: '/.well-known/openid-configuration', ca, timeout: 5000 },
    res => { res.resume(); resolve(res.statusCode === 200); });
  req.on('error', () => resolve(false));
  req.on('timeout', () => req.destroy());
  req.end();
});
