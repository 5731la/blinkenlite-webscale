// Shared frontend types mirroring Go API structs.

/** Matches altcha.ChallengeResponse from internal/altcha/altcha.go */
export interface ChallengeResponse {
  challenge: {
    parameters: {
      algorithm: string;
      nonce: string;
      salt: string;
      cost: number;
      keyLength: number;
      keyPrefix: string;
      keySignature?: string;
      memoryCost?: number;
      parallelism?: number;
      expiresAt?: number;
      data?: Record<string, unknown>;
    };
    signature?: string;
  };
}

/** Preset summary as returned by GET /api/presets */
export interface PresetSummary {
  slug: string;
  name: string;
  tags: string;
  mode: string;
  grid_width: number;
}

/** Full preset detail as returned by GET /api/presets/{slug} */
export interface Preset extends PresetSummary {
  code: string;
  created_at: string;
  updated_at: string;
}