export type Role = 'admin' | 'user';

export interface User {
  id: string;
  fullName: string;
  email: string;
  phone: string;
  role: Role;
  active: boolean;
  faceEnrolled: boolean;
  faceSamples: number;
  hasPassword: boolean;
  createdAt: string;
  updatedAt: string;
}

export type CardStatus = 'pending' | 'active' | 'disabled';

export interface UserRef {
  id: string;
  fullName: string;
  email: string;
}

export interface Card {
  uid: string;
  status: CardStatus;
  deviceId: string;
  scannedAt: string;
  assignedAt: string | null;
  faceSamples: number;
  user: UserRef | null;
}

export type AccessMethod = 'card' | 'face' | 'otp' | 'offline';
export type AccessResult = 'granted' | 'denied';

export interface AccessLog {
  id: number;
  deviceId: string;
  cardUid: string;
  method: AccessMethod;
  result: AccessResult;
  reason: string;
  createdAt: string;
  user: UserRef | null;
}

export interface AccessLogPage {
  logs: AccessLog[];
  nextBefore: number | null;
}

export interface DayCount {
  day: string;
  granted: number;
  denied: number;
}

export interface Device {
  id: string;
  online: boolean | null;
  lastSeen: string | null;
}

export interface Overview {
  today: DayCount;
  week: DayCount[];
  byHour: number[];
  byMethod: Partial<Record<AccessMethod, number>>;
  lastAccess: string | null;
  recent: AccessLog[];
  timeZone: string;
  devices: Device[];
  users?: {
    total: number;
    active: number;
    withoutFace: number;
    withoutCard: number;
  };
  cards?: { active: number; pending: number; disabled: number };
  deniedBursts?: {
    cardUid: string;
    count: number;
    last: string;
    user: UserRef | null;
  }[];
}

export type EnrollState =
  'started' | 'ready' | 'scanned' | 'cancelled' | 'timeout' | 'busy';

export interface EnrollStatus {
  state: EnrollState;
  deviceId: string;
  uid?: string;
  startedBy?: string;
  expiresAt: number;
}

export interface FaceStatus {
  phase: 'enroll' | 'verify';
  state:
    | 'started'
    | 'prompt'
    | 'capturing'
    | 'sample'
    | 'matched'
    | 'mismatch'
    | 'done'
    | 'failed'
    | 'busy';
  uid: string;
  sample: number;
  total: number;
  message: string;
  deviceId: string;
}

export interface Me {
  user: User;
  elevatedUntil: string | null;
}
