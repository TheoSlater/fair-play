/** Leave the app for another page (Google's sign-in). A module of its own so tests can replace it. */
export function leaveFor(url: string): void {
  window.location.assign(url)
}
