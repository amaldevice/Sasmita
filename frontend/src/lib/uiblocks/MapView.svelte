<script lang="ts">
  import { onDestroy, onMount, untrack } from 'svelte';
  import L from 'leaflet';
  import 'leaflet/dist/leaflet.css';
  import Icon from '../Icon.svelte';
  import { i18n } from '../i18n.svelte';
  import { displayValue } from '../uiblocks';

  export interface MapMarker {
    id: string;
    label: string;
    lat: number;
    lng: number;
    stepId?: string;
    detail?: string;
  }

  interface Props {
    label?: string;
    markers?: Record<string, unknown>[];
    activeStepKey?: string | null;
    onSelectStep?: (stepKey: string) => void;
  }
  let { label = '', markers = [], activeStepKey = null, onSelectStep }: Props = $props();

  const normalizedMarkers = $derived.by(() => {
    const out: MapMarker[] = [];
    for (let i = 0; i < markers.length; i++) {
      const m = markers[i];
      const lat = typeof m.lat === 'number' ? m.lat : Number(m.lat);
      const lngRaw = typeof m.lng === 'number' ? m.lng : m.lon;
      const lng = typeof lngRaw === 'number' ? lngRaw : Number(lngRaw);
      if (!Number.isFinite(lat) || !Number.isFinite(lng)) continue;
      out.push({
        id: displayValue(m.id ?? '') || `m-${i}`,
        label: displayValue(m.label ?? m.title ?? `Pin ${i + 1}`),
        lat,
        lng,
        stepId: typeof m.stepId === 'string' && m.stepId ? m.stepId : undefined,
        detail: displayValue(m.detail ?? ''),
      });
    }
    return out;
  });

  let containerEl = $state<HTMLDivElement | null>(null);
  let tilesMode = $state<'offline' | 'allowed' | 'error'>('offline');
  let selectedMarkerId = $state<string | null>(null);

  let mapInstance: L.Map | null = null;
  let vectorLayer: L.GridLayer | null = null;
  let tileLayer: L.TileLayer | null = null;
  let markerLayer: L.LayerGroup | null = null;
  let themeObserver: MutationObserver | null = null;
  let resizeObserver: ResizeObserver | null = null;
  let lastSyncedStep: string | null = null;

  function themeName(): 'dark' | 'light' {
    return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark';
  }

  function reducedMotion(): boolean {
    return window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false;
  }

  function createVectorGrid(): L.GridLayer {
    const Grid = L.GridLayer.extend({
      createTile(coords: L.Coords) {
        const canvas = document.createElement('canvas');
        const size = this.getTileSize();
        canvas.width = size.x;
        canvas.height = size.y;
        const ctx = canvas.getContext('2d');
        if (ctx) {
          const isLight = themeName() === 'light';
          ctx.fillStyle = isLight ? '#f3ece4' : '#161121';
          ctx.fillRect(0, 0, size.x, size.y);
          ctx.strokeStyle = isLight ? '#dfd4d8' : '#261e36';
          ctx.lineWidth = 1;
          ctx.strokeRect(0.5, 0.5, size.x - 1, size.y - 1);
          ctx.beginPath();
          for (let g = 64; g < size.x; g += 64) {
            ctx.moveTo(g + 0.5, 0);
            ctx.lineTo(g + 0.5, size.y);
            ctx.moveTo(0, g + 0.5);
            ctx.lineTo(size.x, g + 0.5);
          }
          ctx.stroke();
          if (Math.abs(coords.x + coords.y) % 2 === 0) {
            ctx.fillStyle = isLight ? 'rgba(106,63,217,0.04)' : 'rgba(179,155,255,0.04)';
            ctx.fillRect(16, 16, size.x - 32, size.y - 32);
          }
        }
        return canvas;
      },
    });
    return new (Grid as unknown as { new (): L.GridLayer })();
  }

  function detachExternalTiles(): void {
    if (tileLayer && mapInstance) {
      mapInstance.removeLayer(tileLayer);
    }
    tileLayer = null;
  }

  function attachExternalTiles(): void {
    if (!mapInstance) return;
    detachExternalTiles();
    if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      tilesMode = 'error';
      return;
    }
    const variant = themeName() === 'light' ? 'light_all' : 'dark_all';
    const next = L.tileLayer(`https://{s}.basemaps.cartocdn.com/${variant}/{z}/{x}/{y}.png`, {
      subdomains: 'abcd',
      maxZoom: 18,
    });
    next.on('tileerror', () => {
      detachExternalTiles();
      tilesMode = 'error';
    });
    tileLayer = next.addTo(mapInstance);
    tilesMode = 'allowed';
  }

  function setOfflineMode(): void {
    detachExternalTiles();
    tilesMode = 'offline';
  }

  function selectMarker(marker: MapMarker): void {
    selectedMarkerId = marker.id;
    const stepKey = marker.stepId ?? marker.id;
    lastSyncedStep = stepKey;
    onSelectStep?.(stepKey);
    renderMarkers();
  }

  function renderMarkers(): void {
    if (!markerLayer || !mapInstance) return;
    markerLayer.clearLayers();
    const list = untrack(() => normalizedMarkers);
    if (list.length > 1) {
      L.polyline(
        list.map((m) => [m.lat, m.lng] as L.LatLngExpression),
        {
          color: themeName() === 'light' ? '#6a3fd9' : '#b39bff',
          weight: 2,
          opacity: 0.7,
          dashArray: '5 5',
        },
      ).addTo(markerLayer);
    }
    for (const m of list) {
      const active = selectedMarkerId === m.id;
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = active ? 'map-pin active' : 'map-pin';
      btn.setAttribute('data-testid', `map-marker-${m.id}`);
      btn.setAttribute('aria-label', m.label);
      btn.setAttribute('aria-pressed', active ? 'true' : 'false');
      btn.title = m.label;
      btn.textContent = m.label;
      L.DomEvent.disableClickPropagation(btn);
      btn.onclick = (event) => {
        event.stopPropagation();
        selectMarker(m);
      };
      const icon = L.divIcon({
        className: 'sasmita-div-icon',
        html: btn,
        iconSize: [0, 0],
        iconAnchor: [0, 0],
      });
      L.marker([m.lat, m.lng], { icon, keyboard: false }).addTo(markerLayer);
    }
  }

  onMount(() => {
    if (!containerEl) return;
    const initialList = untrack(() => normalizedMarkers);
    const center: L.LatLngExpression =
      initialList.length > 0 ? [initialList[0].lat, initialList[0].lng] : [-2.5, 117.0];

    const map = L.map(containerEl, {
      center,
      zoom: 5,
      zoomControl: true,
      attributionControl: false,
      fadeAnimation: false,
      zoomAnimation: !reducedMotion(),
      markerZoomAnimation: !reducedMotion(),
    });
    mapInstance = map;

    vectorLayer = createVectorGrid().addTo(map);
    markerLayer = L.layerGroup().addTo(map);

    if (initialList.length > 1) {
      const bounds = L.latLngBounds(initialList.map((m) => [m.lat, m.lng] as L.LatLngExpression));
      map.fitBounds(bounds, { padding: [36, 36], animate: false, maxZoom: 7 });
    } else if (initialList.length === 1) {
      map.setView([initialList[0].lat, initialList[0].lng], 6, { animate: false });
    }

    renderMarkers();

    themeObserver = new MutationObserver(() => {
      if (vectorLayer && mapInstance) {
        vectorLayer.redraw();
      }
      renderMarkers();
      if (tilesMode === 'allowed') {
        attachExternalTiles();
      }
    });
    themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme'],
    });
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => {
        mapInstance?.invalidateSize();
      });
      resizeObserver.observe(containerEl);
    }
  });

  onDestroy(() => {
    resizeObserver?.disconnect();
    resizeObserver = null;
    themeObserver?.disconnect();
    themeObserver = null;
    detachExternalTiles();
    mapInstance?.remove();
    mapInstance = null;
    vectorLayer = null;
    markerLayer = null;
  });

  $effect(() => {
    void normalizedMarkers;
    renderMarkers();
  });

  $effect(() => {
    const key = activeStepKey;
    if (!key || key === lastSyncedStep) return;
    lastSyncedStep = key;
    const list = normalizedMarkers;
    const idx = Number(key);
    const match =
      list.find((m) => m.stepId === key || m.id === key) ??
      (Number.isInteger(idx) && idx >= 0 && idx < list.length ? list[idx] : undefined);
    if (!match) return;
    selectedMarkerId = match.id;
    renderMarkers();
    mapInstance?.panTo([match.lat, match.lng], { animate: !reducedMotion() });
  });

  const selectedMarker = $derived(normalizedMarkers.find((m) => m.id === selectedMarkerId) ?? null);
  const statusText = $derived(
    tilesMode === 'allowed'
      ? i18n.t('mapOnlineStatus')
      : tilesMode === 'error'
        ? i18n.t('mapTileErrorStatus')
        : i18n.t('mapOfflineStatus'),
  );
</script>

<div class="map-wrap" data-testid="ui-map">
  {#if label}<div class="caption">{label}</div>{/if}

  <div class="egress-bar" data-testid="map-egress-bar" data-egress={tilesMode}>
    <span class="status">
      <Icon name={tilesMode === 'allowed' ? 'globe' : 'shield'} size={13} />
      <span>{statusText}</span>
    </span>
    <div class="egress-actions">
      {#if tilesMode === 'allowed'}
        <button
          type="button"
          class="egress-btn"
          data-testid="map-offline-btn"
          onclick={setOfflineMode}
        >
          {i18n.t('mapUseOffline')}
        </button>
      {:else}
        <button
          type="button"
          class="egress-btn allow"
          data-testid="map-allow-tiles"
          onclick={attachExternalTiles}
        >
          {i18n.t('mapAllowTiles')}
        </button>
      {/if}
    </div>
  </div>

  <div class="canvas" bind:this={containerEl} data-testid="ui-map-canvas"></div>

  {#if selectedMarker}
    <div class="detail" data-testid="map-detail">
      <div class="detail-head">
        <strong>{selectedMarker.label}</strong>
        <span class="coords num"
          >{selectedMarker.lat.toFixed(4)}, {selectedMarker.lng.toFixed(4)}</span
        >
      </div>
      {#if selectedMarker.detail}<p class="detail-copy">{selectedMarker.detail}</p>{/if}
    </div>
  {/if}
</div>

<style>
  .map-wrap {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .caption {
    color: var(--text);
    font-size: 13px;
    font-weight: 500;
  }
  .egress-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 7px 10px;
    border: 1px solid var(--line);
    border-radius: 8px;
    background: var(--ground);
    font-size: 12px;
  }
  .status {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--mute);
  }
  .egress-bar[data-egress='allowed'] .status {
    color: var(--accent);
  }
  .egress-bar[data-egress='error'] .status {
    color: var(--attn);
  }
  .egress-actions {
    display: inline-flex;
    gap: 6px;
  }
  .egress-btn {
    padding: 4px 9px;
    border: 1px solid var(--line-strong);
    border-radius: 6px;
    background: var(--surface);
    color: var(--text);
    font-size: 11.5px;
    transition: border-color 140ms var(--ease-out);
  }
  .egress-btn:hover {
    border-color: var(--accent);
  }
  .egress-btn.allow {
    border-color: var(--accent);
    background: var(--violet-wash);
  }
  .canvas {
    width: 100%;
    height: 240px;
    border: 1px solid var(--line);
    border-radius: 8px;
    overflow: hidden;
    background: var(--ground);
  }
  .canvas :global(.leaflet-container) {
    background: var(--ground);
    font-family: var(--ui);
  }
  .canvas :global(.leaflet-control-zoom a) {
    background: var(--surface);
    color: var(--text);
    border-color: var(--line-strong);
  }
  .canvas :global(.leaflet-control-zoom a:hover) {
    background: var(--surface-raise);
    color: var(--text);
  }
  .canvas :global(.sasmita-div-icon) {
    background: none;
    border: none;
  }
  .canvas :global(.map-pin) {
    transform: translate(-50%, -100%);
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    padding: 3px 8px;
    border: 1px solid var(--line-strong);
    border-radius: 999px;
    background: var(--surface);
    color: var(--text);
    font-size: 11.5px;
    font-weight: 500;
    white-space: nowrap;
    box-shadow: var(--shadow);
  }
  .canvas :global(.map-pin.active) {
    border-color: var(--accent);
    background: var(--accent);
    color: var(--ink-btn-text);
  }
  .detail {
    padding: 9px 11px;
    border: 1px solid var(--accent);
    border-radius: 8px;
    background: var(--violet-wash);
    font-size: 12.5px;
  }
  .detail-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
    min-width: 0;
  }
  .detail-head strong {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .coords {
    color: var(--mute);
    font-family: var(--mono);
    font-size: 11px;
    font-variant-numeric: tabular-nums;
  }
  .detail-copy {
    margin: 3px 0 0;
    overflow-wrap: anywhere;
    color: var(--mute);
    line-height: 1.45;
  }
  @media (prefers-reduced-motion: reduce) {
    .egress-btn {
      transition: none;
    }
  }
</style>
