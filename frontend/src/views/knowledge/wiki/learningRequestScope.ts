// Invalidate late responses after switching knowledge bases, clearing the
// profile, or unmounting. The server independently enforces generation checks.
export class LearningRequestScope {
  private revision = 0
  capture(): () => boolean {
    const revision = this.revision
    return () => revision === this.revision
  }
  invalidate(): void {
    this.revision += 1
  }
}
