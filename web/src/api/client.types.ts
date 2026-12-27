// Nothing runs this file. It fails the type check if the client accepts a wrong call.
import { api, type Problem } from "./client";

export async function rightCalls(): Promise<string> {
  const { data, error } = await api.GET("/api/v1/session");
  if (error) {
    const problem: Problem = error;
    return problem.code === "session.missing" ? "signed out" : problem.code;
  }
  return data.displayName;
}

export async function wrongCalls(): Promise<void> {
  // @ts-expect-error This path does not exist.
  await api.GET("/api/v1/nothing");
  // @ts-expect-error This path has no such method.
  await api.POST("/api/v1/session");

  const { data, error } = await api.GET("/api/v1/session");
  // @ts-expect-error Without a check there may be no data.
  data.displayName;
  // @ts-expect-error This field does not exist.
  data?.email;
  // @ts-expect-error This code does not exist.
  error?.code === "session.unknown";
}
