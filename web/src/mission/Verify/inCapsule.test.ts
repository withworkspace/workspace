import { describe, expect, it } from "vitest";
import { inCapsule } from "./inCapsule";

describe("inCapsule", () => {
  it("cds into the capsule first", () => {
    expect(inCapsule("just try up", "/Users/me/ws/repos/workspace/try-it")).toBe("cd /Users/me/ws/repos/workspace/try-it && just try up");
  });
  it("quotes a path the shell would split", () => {
    expect(inCapsule("just try up", "/Users/me/My Work/it's")).toBe(`cd '/Users/me/My Work/it'\\''s' && just try up`);
  });
  it("leaves the command alone without a capsule", () => {
    expect(inCapsule("just try up")).toBe("just try up");
  });
});
