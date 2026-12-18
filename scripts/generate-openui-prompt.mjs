#!/usr/bin/env node
import { writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { generateSasmitaOpenUIPrompt } from '../frontend/src/lib/openui/spec.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const outPath = resolve(here, '../internal/genui/openui_prompt.txt');
const prompt = generateSasmitaOpenUIPrompt().trimEnd() + '\n';

writeFileSync(outPath, prompt, 'utf8');
console.log(`Generated ${outPath} (${prompt.length} bytes)`);
