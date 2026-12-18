import type { Library } from '@openuidev/svelte-lang';
import type { Component } from 'svelte';

export const OPENUI_INLINE_PREAMBLE: string;
export const tier1Schemas: Record<string, unknown>;
export function buildSasmitaOpenUILibrary(renderers?: Record<string, Component<any>>): Library;
export function generateSasmitaOpenUIPrompt(): string;
