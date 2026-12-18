import { describe, expect, it } from 'vitest';
import { msigFailReason, msigMemberName, msigTone } from './msigApi';

const uid = 'ab'.repeat(32);

describe('msigMemberName', () => {
  it('prefers the nickname', () => {
    expect(msigMemberName({ uid, nick: 'alice' })).toBe('alice');
  });

  it('falls back to the start of the id, marked as cut', () => {
    expect(msigMemberName({ uid })).toBe(`${uid.slice(0, 12)}…`);
    expect(msigMemberName({ uid, nick: '' })).toBe(`${uid.slice(0, 12)}…`);
  });

  it('leaves a short id whole and copes with none', () => {
    expect(msigMemberName({ uid: 'abc' })).toBe('abc');
    expect(msigMemberName({})).toBe('');
  });
});

describe('msigFailReason', () => {
  it('says plainly what this member did', () => {
    expect(msigFailReason('cancelled locally')).toBe('You cancelled this setup.');
    expect(msigFailReason('declined locally')).toBe('You declined this invitation.');
    expect(msigFailReason('invite round expired')).toBe('This setup expired before everyone joined.');
  });

  it('passes any other reason through after a lead-in', () => {
    expect(msigFailReason('declined by bob')).toBe('Setup stopped: declined by bob');
  });
});

describe('msigTone', () => {
  it.each([
    ['active', 'success'],
    ['confirmed', 'success'],
    ['broadcast', 'success'],
    ['pending_import', 'warning'],
    ['incoming', 'warning'],
    ['failed', 'destructive'],
    ['declined', 'destructive'],
    ['aborted', 'destructive'],
    ['superseded', 'destructive'],
    ['collecting', 'muted'],
    ['inviting', 'muted'],
  ] as const)('tones %s as %s', (status, tone) => {
    expect(msigTone(status)).toBe(tone);
  });
});
