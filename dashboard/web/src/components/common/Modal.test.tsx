// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Modal } from './Modal';

afterEach(cleanup);

const open = (
  props: { busy?: boolean; onSubmit?: () => void; closeOnBackdrop?: boolean; withClose?: boolean } = {},
) => {
  const onClose = vi.fn();
  const view = render(
    <div data-testid="page">
      <Modal
        onClose={props.withClose === false ? undefined : onClose}
        busy={props.busy}
        closeOnBackdrop={props.closeOnBackdrop}
        labelledBy="dlg-title"
        as={props.onSubmit ? 'form' : 'div'}
        onSubmit={props.onSubmit}
      >
        <h2 id="dlg-title">Title</h2>
        <button type="submit">inside</button>
      </Modal>
    </div>,
  );
  return { onClose, view };
};

const backdropOf = (el: HTMLElement) => el.closest('[role="dialog"]')!.parentElement!;

describe('Modal', () => {
  it('renders into the body, outside the page that opened it', () => {
    const { view } = open();
    const inside = screen.getByText('inside');
    expect(view.getByTestId('page').contains(inside)).toBe(false);
    expect(document.body.contains(inside)).toBe(true);
  });

  it('is a labelled modal dialog', () => {
    open();
    const dialog = screen.getByRole('dialog');
    expect(dialog.getAttribute('aria-modal')).toBe('true');
    expect(dialog.getAttribute('aria-labelledby')).toBe('dlg-title');
  });

  it('closes on Escape, not on a click inside', () => {
    const { onClose } = open();
    fireEvent.click(screen.getByText('inside'));
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('closes on a backdrop click only with closeOnBackdrop', () => {
    const { onClose } = open();
    fireEvent.click(backdropOf(screen.getByText('inside')));
    expect(onClose).not.toHaveBeenCalled();
    cleanup();
    const second = open({ closeOnBackdrop: true });
    fireEvent.click(screen.getByText('inside'));
    expect(second.onClose).not.toHaveBeenCalled();
    fireEvent.click(backdropOf(screen.getByText('inside')));
    expect(second.onClose).toHaveBeenCalledTimes(1);
  });

  it('stays open while busy', () => {
    const { onClose } = open({ busy: true, closeOnBackdrop: true });
    fireEvent.keyDown(window, { key: 'Escape' });
    fireEvent.click(backdropOf(screen.getByText('inside')));
    expect(onClose).not.toHaveBeenCalled();
  });

  it('cannot be dismissed without onClose', () => {
    open({ withClose: false, closeOnBackdrop: true });
    fireEvent.keyDown(window, { key: 'Escape' });
    fireEvent.click(backdropOf(screen.getByText('inside')));
    expect(screen.getByText('inside')).toBeTruthy();
  });

  it('closes only the topmost of two stacked modals on Escape', () => {
    const outer = vi.fn();
    const inner = vi.fn();
    render(
      <Modal onClose={outer}>
        <p>outer</p>
        <Modal onClose={inner}>
          <p>inner</p>
        </Modal>
      </Modal>,
    );
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(inner).toHaveBeenCalledTimes(1);
    expect(outer).not.toHaveBeenCalled();
  });

  it('leaves an Escape that a control inside already handled', () => {
    const { onClose } = open();
    const handled = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
    handled.preventDefault();
    window.dispatchEvent(handled);
    expect(onClose).not.toHaveBeenCalled();
  });

  it('submits when it is the form', () => {
    const onSubmit = vi.fn((e?: { preventDefault?: () => void }) => e?.preventDefault?.());
    open({ onSubmit });
    fireEvent.click(screen.getByText('inside'));
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });
});
