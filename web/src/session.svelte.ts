import { ApiError, createClient } from "./api";

export interface User {
  id: number;
  username: string;
  name: string;
  is_admin: boolean;
}

interface Signed {
  user: User;
  csrf_token: string;
}

class Session {
  user = $state<User | null>(null);
  /** false until the first check, so the page does not flash the sign-in form */
  ready = $state(false);
  private csrf = "";
  readonly api = createClient({
    csrf: () => this.csrf,
    onUnauthorized: () => {
      this.user = null;
    },
  });

  private set(s: Signed | null) {
    this.user = s?.user ?? null;
    this.csrf = s?.csrf_token ?? "";
  }

  /** after a reload the cookie may still be good; ask the server who it is */
  async load() {
    try {
      this.set(await this.api.get<Signed>("/session"));
    } catch (e) {
      if (!(e instanceof ApiError)) throw e;
      this.set(null);
    }
    this.ready = true;
  }

  async login(username: string, password: string) {
    this.set(await this.api.send<Signed>("POST", "/session", { username, password }));
  }

  async logout() {
    try {
      await this.api.send("DELETE", "/session");
    } finally {
      this.set(null);
    }
  }
}

export const session = new Session();
