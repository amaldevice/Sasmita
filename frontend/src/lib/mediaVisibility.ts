/**
 * Off-screen unloading for sent images, following the artifact lifecycle rule:
 * a live view holds a decoded preview, a parked view keeps only the descriptor.
 * The app-owned preview URL is restored on re-entry; no bytes are cached here.
 */
const BLANK = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==';

export function mediaVisibility(node: HTMLImageElement, previewUrl: string) {
  let src = previewUrl;
  node.dataset.mediaView = 'live';

  const park = () => {
    node.src = BLANK;
    node.dataset.mediaView = 'parked';
  };
  const live = () => {
    node.src = src;
    node.dataset.mediaView = 'live';
  };

  if (typeof IntersectionObserver === 'undefined') return { update(next: string) { src = next; live(); } };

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
