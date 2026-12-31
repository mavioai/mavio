// Interactive MapLibre GL slippy map, mini-map widget and GPS Location Picker
// modal (zero Google Maps API key required; free Carto dark/light vector/raster
// styles with offline reverse geocoding via Mavio's libs/geodata).
import {
  photoMediaUrl,
  type ServerEntry,
  usePhotoAlbumMapClusters,
  usePhotoMapClusters,
  usePhotoReverseGeocode,
  usePhotoSearch,
} from "@mavio/client-ts";
import * as maplibregl from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
import { useEffect, useMemo, useRef, useState } from "react";

import { Icon } from "../icon.tsx";
import { JustifiedPhotoGrid, photoAssetToGridTile } from "./justified-grid.tsx";

function mapStyle(dark: boolean): maplibregl.StyleSpecification {
  const tileUrl = dark
    ? "https://a.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}@2x.png"
    : "https://a.basemaps.cartocdn.com/rastertiles/voyager/{z}/{x}/{y}@2x.png";
  return {
    version: 8,
    sources: {
      osm: {
        type: "raster",
        tiles: [tileUrl],
        tileSize: 256,
        attribution: "© OpenStreetMap · © CARTO",
      },
    },
    layers: [{ id: "osm-tiles", type: "raster", source: "osm", minzoom: 0, maxzoom: 19 }],
  };
}

function isDarkTheme(): boolean {
  if (typeof document === "undefined") return true;
  const dt = document.documentElement.dataset.theme;
  if (dt === "light") return false;
  if (dt === "dark") return true;
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches ?? true;
}

/**
 * Full-page interactive MapLibre GL photo map with viewport cluster pins,
 * filter controls, and click-to-browse split-screen photo drawer.
 */
export function PhotoMapView({
  server,
  onOpenAsset,
  initialCenter,
  initialZoom = 2.2,
  albumId,
  albumClusters,
}: {
  server: ServerEntry | undefined;
  onOpenAsset: (id: string, list: string[]) => void;
  initialCenter?: [number, number];
  initialZoom?: number;
  albumId?: string;
  albumClusters?: {
    geohash: string;
    latitude: number;
    longitude: number;
    count: number;
    coverItemId: string;
    coverThumbUrl: string;
    city: string;
    country: string;
  }[];
}) {
  const mapElRef = useRef<HTMLDivElement>(null);
  const mapRef = useRef<maplibregl.Map | null>(null);
  const markersRef = useRef<maplibregl.Marker[]>([]);

  const [dark, setDark] = useState(isDarkTheme);
  const [favoriteOnly, setFavoriteOnly] = useState(false);
  const [withPartners, setWithPartners] = useState(true);
  const [bounds, setBounds] = useState({ west: -180, south: -85, east: 180, north: 85, zoom: Math.round(initialZoom) });
  const [selectedPin, setSelectedPin] = useState<{ geohash: string; city: string; country: string; lat: number; lon: number } | null>(null);

  const albumClustersQuery = usePhotoAlbumMapClusters(server, albumId, bounds.zoom);
  const clustersQuery = usePhotoMapClusters(
    server,
    { ...bounds, favoriteOnly, withPartners },
    !albumClusters && !albumId,
  );
  const clusters = albumClusters ?? (albumId ? albumClustersQuery.data : clustersQuery.data) ?? [];

  // P1-06: Query by exact geohashPrefix (+ albumId when viewing an album map) so
  // offshore/wilderness pins never return global photos and sub-city pins stay exact.
  const pinPhotos = usePhotoSearch(
    server,
    {
      geohashPrefix: selectedPin?.geohash || undefined,
      albumId: albumId || undefined,
      hasLocationOnly: true,
      favoriteOnly: albumId ? undefined : favoriteOnly,
      withPartners: albumId ? false : withPartners,
      limit: 120,
    },
    !!selectedPin,
  );

  // Initialize MapLibre instance.
  useEffect(() => {
    const el = mapElRef.current;
    if (!el) return;
    const map = new maplibregl.Map({
      container: el,
      style: mapStyle(dark),
      center: initialCenter ?? [15, 25],
      zoom: initialZoom,
      attributionControl: { compact: true },
    });
    map.addControl(new maplibregl.NavigationControl({ showCompass: true }), "top-right");
    mapRef.current = map;

    const syncBounds = () => {
      const b = map.getBounds();
      setBounds({
        west: b.getWest(),
        south: b.getSouth(),
        east: b.getEast(),
        north: b.getNorth(),
        zoom: Math.max(1, Math.min(18, Math.round(map.getZoom()))),
      });
    };
    map.on("moveend", syncBounds);
    map.on("load", syncBounds);

    return () => {
      markersRef.current.forEach((m) => m.remove());
      markersRef.current = [];
      map.remove();
      mapRef.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dark]);

  // Render photo thumbnail cluster pins whenever clusters update.
  useEffect(() => {
    const map = mapRef.current;
    if (!map) return;
    markersRef.current.forEach((m) => m.remove());
    markersRef.current = [];

    for (const c of clusters) {
      const btn = document.createElement("button");
      btn.type = "button";
      btn.className =
        "group relative flex size-13 cursor-pointer items-center justify-center rounded-full border-2 border-white bg-surface-raised shadow-lg transition-transform hover:scale-110 focus:outline-none";
      // P2-06: Build marker DOM safely with createElement (never innerHTML interpolation).
      const thumb = photoMediaUrl(server, c.coverThumbUrl);
      const img = document.createElement("img");
      img.src = thumb;
      img.alt = "";
      img.className = "size-full rounded-full object-cover";
      btn.appendChild(img);
      if (c.count > 1) {
        const badge = document.createElement("span");
        badge.className =
          "absolute -top-1.5 -right-1.5 rounded-full bg-accent px-1.5 py-0.5 text-[10px] font-bold text-white shadow";
        badge.textContent = String(c.count);
        btn.appendChild(badge);
      }
      btn.title = [c.city, c.country].filter(Boolean).join(", ") || `${c.count} photos`;
      btn.addEventListener("click", (e) => {
        e.stopPropagation();
        if (c.count === 1) {
          onOpenAsset(c.coverItemId, [c.coverItemId]);
        } else if (map.getZoom() < 11 && !c.city && !c.geohash) {
          map.flyTo({ center: [c.longitude, c.latitude], zoom: Math.min(13, map.getZoom() + 3) });
        } else {
          setSelectedPin({ geohash: c.geohash, city: c.city, country: c.country, lat: c.latitude, lon: c.longitude });
        }
      });
      const marker = new maplibregl.Marker({ element: btn })
        .setLngLat([c.longitude, c.latitude])
        .addTo(map);
      markersRef.current.push(marker);
    }
  }, [clusters, onOpenAsset, server]);

  const pinTiles = useMemo(
    () => (pinPhotos.data?.assets ?? []).map((a) => photoAssetToGridTile(server, a)),
    [pinPhotos.data?.assets, server],
  );

  return (
    <div className="relative flex h-full min-h-[520px] w-full flex-1 overflow-hidden rounded-2xl border border-border">
      <div ref={mapElRef} className="h-full w-full" />

      {/* Top-left floating filter pills */}
      <div className="absolute top-3 left-3 z-10 flex flex-wrap items-center gap-2 rounded-xl border border-border bg-surface-raised/90 px-3 py-2 shadow-level2 backdrop-blur-md">
        <span className="text-xs font-semibold text-on-background">
          {clusters.reduce((s, c) => s + c.count, 0)} geotagged
        </span>
        <button
          type="button"
          onClick={() => setFavoriteOnly((v) => !v)}
          className={`rounded-lg px-2 py-1 text-xs font-medium ${favoriteOnly ? "bg-accent text-white" : "bg-fill text-text-secondary hover:text-on-background"}`}
        >
          Favorites
        </button>
        <button
          type="button"
          onClick={() => setWithPartners((v) => !v)}
          className={`rounded-lg px-2 py-1 text-xs font-medium ${withPartners ? "bg-accent text-white" : "bg-fill text-text-secondary hover:text-on-background"}`}
        >
          Partners
        </button>
        <button
          type="button"
          onClick={() => setDark((v) => !v)}
          className="rounded-lg bg-fill px-2 py-1 text-xs font-medium text-text-secondary hover:text-on-background"
        >
          {dark ? "Light map" : "Dark map"}
        </button>
        <button
          type="button"
          onClick={() => mapRef.current?.flyTo({ center: [15, 25], zoom: 2.2 })}
          className="rounded-lg bg-fill px-2 py-1 text-xs font-medium text-text-secondary hover:text-on-background"
        >
          Reset
        </button>
      </div>

      {/* Split-screen cluster photo drawer */}
      {selectedPin && (
        <aside className="absolute top-3 right-3 bottom-3 z-20 flex w-96 max-w-[calc(100%-1.5rem)] flex-col overflow-hidden rounded-2xl border border-border bg-surface-raised/95 shadow-level3 backdrop-blur-xl">
          <div className="flex items-center justify-between border-b border-border px-4 py-3">
            <div>
              <div className="type-callout font-semibold">
                {[selectedPin.city, selectedPin.country].filter(Boolean).join(", ") || "Location"}
              </div>
              <div className="text-xs text-text-secondary">
                {selectedPin.lat.toFixed(4)}, {selectedPin.lon.toFixed(4)}
              </div>
            </div>
            <button
              type="button"
              onClick={() => setSelectedPin(null)}
              aria-label="Close drawer"
              className="rounded-lg p-1.5 hover:bg-fill"
            >
              <Icon name="close" size={16} />
            </button>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto p-3">
            <JustifiedPhotoGrid
              tiles={pinTiles}
              targetRowHeight={120}
              selectable={false}
              onOpen={(id) => onOpenAsset(id, pinTiles.map((t) => t.id))}
              emptyLabel="No photos in this cluster"
            />
          </div>
        </aside>
      )}
    </div>
  );
}

/** Compact 170px embedded MapLibre mini-map for the Lightbox Info sidebar. */
export function MiniMapWidget({
  latitude,
  longitude,
  onClick,
}: {
  latitude: number;
  longitude: number;
  onClick?: () => void;
}) {
  const elRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = elRef.current;
    if (!el) return;
    const map = new maplibregl.Map({
      container: el,
      style: mapStyle(isDarkTheme()),
      center: [longitude, latitude],
      zoom: 12,
      interactive: false,
      attributionControl: false,
    });
    new maplibregl.Marker({ color: "#3b82f6" }).setLngLat([longitude, latitude]).addTo(map);
    return () => map.remove();
  }, [latitude, longitude]);

  return (
    <div
      role={onClick ? "button" : undefined}
      tabIndex={onClick ? 0 : undefined}
      onClick={onClick}
      onKeyDown={(e) => {
        if (onClick && (e.key === "Enter" || e.key === " ")) {
          e.preventDefault();
          onClick();
        }
      }}
      className="relative h-40 w-full cursor-pointer overflow-hidden rounded-xl border border-white/15"
      title="Click to edit location"
    >
      <div ref={elRef} className="h-full w-full" />
    </div>
  );
}

/**
 * Modal native <dialog> allowing click-or-drag GPS location picking on a live
 * MapLibre slippy map with offline reverse-geocoding preview.
 */
export function LocationPickerDialog({
  open,
  server,
  initialLat = 35.6762,
  initialLon = 139.6503,
  onClose,
  onConfirm,
}: {
  open: boolean;
  server: ServerEntry | undefined;
  initialLat?: number;
  initialLon?: number;
  onClose: () => void;
  onConfirm: (lat: number, lon: number) => void;
}) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const mapElRef = useRef<HTMLDivElement>(null);
  const [lat, setLat] = useState(initialLat);
  const [lon, setLon] = useState(initialLon);

  const revGeo = usePhotoReverseGeocode(server, lat, lon, navigator.language || "en");

  useEffect(() => {
    const dlg = dialogRef.current;
    if (!dlg) return;
    if (open && !dlg.open) dlg.showModal();
    if (!open && dlg.open) dlg.close();
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const el = mapElRef.current;
    if (!el) return;
    const map = new maplibregl.Map({
      container: el,
      style: mapStyle(isDarkTheme()),
      center: [lon, lat],
      zoom: 10,
      attributionControl: { compact: true },
    });
    const marker = new maplibregl.Marker({ draggable: true, color: "#3b82f6" })
      .setLngLat([lon, lat])
      .addTo(map);

    marker.on("dragend", () => {
      const p = marker.getLngLat();
      setLat(Number(p.lat.toFixed(6)));
      setLon(Number(p.lng.toFixed(6)));
    });
    map.on("click", (e: maplibregl.MapMouseEvent) => {
      marker.setLngLat(e.lngLat);
      setLat(Number(e.lngLat.lat.toFixed(6)));
      setLon(Number(e.lngLat.lng.toFixed(6)));
    });
    return () => map.remove();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  return (
    <dialog
      ref={dialogRef}
      onClose={onClose}
      aria-labelledby="loc-picker-title"
      className="m-auto w-[min(640px,calc(100vw-2rem))] rounded-2xl border border-border bg-surface-raised p-5 text-on-background shadow-level3 backdrop:bg-black/60 backdrop:backdrop-blur-sm"
    >
      <div className="mb-3 flex items-center justify-between">
        <h1 id="loc-picker-title" className="type-title3 font-semibold">
          Pick Photo Location
        </h1>
        <button type="button" onClick={onClose} aria-label="Close" className="rounded-lg p-1.5 hover:bg-fill">
          <Icon name="close" size={18} />
        </button>
      </div>
      <div ref={mapElRef} className="mb-3 h-72 w-full overflow-hidden rounded-xl border border-border" />
      <div className="mb-3 grid grid-cols-2 gap-2">
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Latitude
          <input
            type="number"
            step="0.000001"
            value={lat}
            onChange={(e) => setLat(Number(e.target.value))}
            className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
          />
        </label>
        <label className="flex flex-col gap-1 text-xs text-text-secondary">
          Longitude
          <input
            type="number"
            step="0.000001"
            value={lon}
            onChange={(e) => setLon(Number(e.target.value))}
            className="rounded-lg border border-border bg-surface px-2.5 py-1.5 text-sm text-on-background"
          />
        </label>
      </div>
      {revGeo.data?.found && (
        <p className="mb-3 text-xs text-text-secondary">
          Resolved place: <strong className="text-on-background">{[revGeo.data.city, revGeo.data.state, revGeo.data.country].filter(Boolean).join(", ")}</strong>
        </p>
      )}
      <div className="flex justify-end gap-2">
        <button type="button" onClick={onClose} className="rounded-lg bg-fill px-3.5 py-1.5 text-sm font-medium hover:bg-fill-strong">
          Cancel
        </button>
        <button
          type="button"
          onClick={() => onConfirm(lat, lon)}
          className="rounded-lg bg-accent px-4 py-1.5 text-sm font-medium text-white hover:opacity-90"
        >
          Save Location
        </button>
      </div>
    </dialog>
  );
}
