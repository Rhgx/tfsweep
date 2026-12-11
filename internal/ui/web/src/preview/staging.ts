// Kept apart from the preview code, which loads only when an effect is shown.
import type { UnusualStaging } from './particles/preview';

export function stagingFor(type: string | undefined): UnusualStaging | null {
  switch (type) {
    case 'Hat':
      return 'cosmetic';
    case 'Taunt':
      return 'taunt';
    case 'Eyes':
      return 'killstreak';
  }
  return null;
}
