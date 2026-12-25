import { copyFileSync, mkdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const built = join(root, 'target/wasm32-unknown-unknown/release/mavio_metadata_tagwasm.wasm');
const dest = join(root, '../internal/tagwasm/tags.wasm');
mkdirSync(dirname(dest), { recursive: true });
copyFileSync(built, dest);
