import type { ApiError } from "./client"

// Every query and mutation in Fair Play fails with an ApiError (see lib/api/client.ts).
declare module "@tanstack/react-query" {
  interface Register {
    defaultError: ApiError
  }
}
