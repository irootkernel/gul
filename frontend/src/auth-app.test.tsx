import {describe, expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {AuthenticatedApp, AuthRejectionNotice, LoginForm} from "./auth-app";
import {AuthFailure, type AuthClient} from "./auth-client";

describe("authentication presentation", () => {
  test("does not render product content before the server session check", () => {
    const client = {localSetupAllowed: false} as AuthClient;
    const html = renderToStaticMarkup(<AuthenticatedApp client={client}><p>Protected operator</p></AuthenticatedApp>);
    expect(html).toContain("Checking your Gul session");
    expect(html).not.toContain("Protected operator");
  });
  test("the login form has one uncontrolled password and no subject field", () => {
    const html = renderToStaticMarkup(<LoginForm onLogin={async () => {}} />);
    expect(html.match(/<input /g)).toHaveLength(1);
    expect(html).toContain('class="read-setup-auth"');
    expect(html).toContain('autoComplete="current-password"');
    expect(html).not.toContain("username");
    expect(html).not.toContain('value="');
    expect(new AuthFailure("credentials").message).toBe("Gul authentication failed");
  });
  test("displays transient 401 correlation metadata on sign-in screen without leaking secrets", () => {
    const html = renderToStaticMarkup(
      <AuthRejectionNotice
        locale="ko"
        rejection={{
          operation: "cockpit.Invoke",
          status: 401,
          code: "session_required",
          reason: "session_missing",
          request_id: "11111111-2222-3333-4444-555555555555",
          source: "api",
        }}
      />,
    );
    expect(html).toContain('role="alert"');
    expect(html).toContain("11111111-2222-3333-4444-555555555555");
    expect(html).toContain("401");
    expect(html).toContain("session_required");
    expect(html).toContain("session_missing");
  });
});
