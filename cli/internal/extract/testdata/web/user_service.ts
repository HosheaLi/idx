import { Injectable } from "./di";
import type { Repo } from "./repo";

export interface User {
  id: string;
  name: string;
}

export type UserID = string;

export const MAX_PAGE = 100;

export class UserService extends Base implements Service {
  private repo: Repo;

  constructor(repo: Repo) {
    this.repo = repo;
  }

  async find(id: UserID): Promise<User | null> {
    return this.repo.get(id);
  }

  private normalize(u: User): User {
    return u;
  }
}

export default function createUserService(repo: Repo): UserService {
  return new UserService(repo);
}

export async function listUsers(page = 1): Promise<User[]> {
  return [];
}

function internalHelper(): void {}
