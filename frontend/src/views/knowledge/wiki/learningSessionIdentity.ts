import { watch } from 'vue'

// A completion response replaces the session object while retaining its ID.
// Only a new identity/visibility transition should reset the user's answers.
export function watchLearningSessionIdentity(
  visible: () => boolean,
  sessionId: () => string | undefined,
  reset: (visible: boolean) => void,
) {
  return watch([visible, sessionId], ([isVisible]) => reset(isVisible))
}
