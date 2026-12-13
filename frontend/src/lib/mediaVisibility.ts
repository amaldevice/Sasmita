/**
 * Off-screen unloading for sent images, following the artifact lifecycle rule:
 * a live view holds a decoded preview, a parked view keeps only the descriptor.
 * The app-owned preview URL is restored on re-entry; no bytes are cached here.
 */
const BLANK = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==';

/** The two observable views of a sent image, mirroring the artifact lifecycle. */
export type MediaView = 'live' | 'parked';

const MEDIA_VIEW: Record<MediaView, MediaView> = { live: 'live', parked: 'parked' };

export function mediaVisibility(node: HTMLImageElement, previewUrl: string) {
  let src = previewUrl;
  node.dataset.mediaView = MEDIA_VIEW.live;

  const park = () => {
    node.src = BLANK;
    node.dataset.mediaView = MEDIA_VIEW.parked;
  };
  const live = () => {
    node.src = src;
    node.dataset.mediaView = MEDIA_VIEW.live;
  };

  if (typeof IntersectionObserver === 'undefined')
    return {
      update(next: string) {
        src = next;
        live();
      },
    };

  const observer = new IntersectionObserver(
    (entries) => {
      if (entries[entries.length - 1].isIntersecting) live();
      else park();
    },
    { rootMargin: '120px' },
  );
  observer.observe(node);

  return {
    update(next: string) {
      src = next;
      live();
    },
    destroy() {
      observer.disconnect();
    },
  };
}
