// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ConfirmDialog } from './ConfirmDialog';
import { DialogProvider, useAlert, useConfirm } from './DialogProvider';

afterEach(cleanup);

describe('ConfirmDialog', () => {
  it('runs onConfirm, then closes and reports success', async () => {
    const onConfirm = vi.fn(async () => {});
    const onClose = vi.fn();
    const onSuccess = vi.fn();
    render(<ConfirmDialog title="Delete?" body="Gone for good." confirmLabel="Delete" onConfirm={onConfirm} onClose={onClose} onSuccess={onSuccess} />);
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onSuccess).toHaveBeenCalledTimes(1);
  });

  it('stays open with the error when onConfirm throws, and cannot be closed while busy', async () => {
    let fail: (e: Error) => void = () => {};
    const onConfirm = () => new Promise<void>((_, reject) => (fail = reject));
    const onClose = vi.fn();
    render(<ConfirmDialog title="Delete?" body="x" confirmLabel="Delete" onConfirm={onConfirm} onClose={onClose} />);
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    expect(screen.getByRole('button', { name: 'Working…' })).toBeTruthy();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(onClose).not.toHaveBeenCalled();
    await act(async () => fail(new Error('node offline')));
    expect(screen.getByText('node offline')).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('enables confirm only once the confirm word is typed', () => {
    render(<ConfirmDialog title="Kill?" body="x" confirmLabel="Kill" confirmWord="kill" onConfirm={() => {}} onClose={() => {}} />);
    const btn = screen.getByRole('button', { name: 'Kill' }) as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'kil' } });
    expect(btn.disabled).toBe(true);
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'kill' } });
    expect(btn.disabled).toBe(false);
  });

  it('shows a single button as an alert', () => {
    render(<ConfirmDialog title="Done" body="x" confirmLabel="OK" alertOnly onConfirm={() => {}} onClose={() => {}} />);
    expect(screen.getByRole('button', { name: 'OK' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
  });

  it('styles a danger confirm with the destructive tone', () => {
    render(<ConfirmDialog title="Delete?" body="x" confirmLabel="Delete" tone="danger" onConfirm={() => {}} onClose={() => {}} />);
    expect(screen.getByRole('button', { name: 'Delete' }).className).toContain('text-destructive');
  });
});

const Asker = ({ onResult }: { onResult: (v: unknown) => void }) => {
  const confirmAction = useConfirm();
  const showAlert = useAlert();
  return (
    <>
      <button onClick={async () => onResult(await confirmAction({ title: 'Sure?', body: 'Really.', confirmLabel: 'Yes' }))}>ask</button>
      <button onClick={async () => onResult(await showAlert({ title: 'Note', body: 'Saved.' }))}>tell</button>
    </>
  );
};

describe('DialogProvider', () => {
  const setup = () => {
    const onResult = vi.fn();
    render(
      <DialogProvider>
        <Asker onResult={onResult} />
      </DialogProvider>,
    );
    return onResult;
  };

  it('resolves confirm with true on confirm', async () => {
    const onResult = setup();
    fireEvent.click(screen.getByText('ask'));
    fireEvent.click(await screen.findByRole('button', { name: 'Yes' }));
    await waitFor(() => expect(onResult).toHaveBeenCalledWith(true));
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('resolves confirm with false on cancel or Escape', async () => {
    const onResult = setup();
    fireEvent.click(screen.getByText('ask'));
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(onResult).toHaveBeenLastCalledWith(false));
    fireEvent.click(screen.getByText('ask'));
    await screen.findByRole('dialog');
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(onResult).toHaveBeenCalledTimes(2));
    expect(onResult).toHaveBeenLastCalledWith(false);
  });

  it('shows an alert with one OK button and resolves once acknowledged', async () => {
    const onResult = setup();
    fireEvent.click(screen.getByText('tell'));
    expect(await screen.findByText('Saved.')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
    expect(onResult).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'OK' }));
    await waitFor(() => expect(onResult).toHaveBeenCalledTimes(1));
  });

  it('queues a second request behind the open one', async () => {
    const onResult = setup();
    fireEvent.click(screen.getByText('ask'));
    fireEvent.click(screen.getByText('tell'));
    await screen.findByText('Really.');
    expect(screen.queryByText('Saved.')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Yes' }));
    expect(await screen.findByText('Saved.')).toBeTruthy();
    expect(onResult).toHaveBeenCalledWith(true);
  });

  it('requires the provider', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    expect(() => render(<Asker onResult={() => {}} />)).toThrow(/DialogProvider/);
  });
});
