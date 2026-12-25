;;; leh.el --- Local Echo Hints for terminal Emacs  -*- lexical-binding: t; -*-

;; Version: 0.1
;; Package-Requires: ((emacs "28.1"))
;; Keywords: terminals

;;; Commentary:

;; Lets the terminal draw typing at once over a slow link (OSC 7600, see
;; spec/local-echo-hints.md).  Turn on with (leh-mode 1).  It does nothing
;; in terminals without support, or in graphical frames.

;;; Code:

(require 'seq)

(defvar leh--insert-commands '(self-insert-command org-self-insert-command)
  "Commands that only insert the typed character.")

(defvar leh--backspace-commands
  '(delete-backward-char backward-delete-char backward-delete-char-untabify
    c-electric-backspace python-indent-dedent-line-backspace org-delete-backward-char)
  "Commands that, after text, erase one character.")

(defun leh--send (string)
  (send-string-to-terminal (concat "\e]7600;" string "\e\\")))

(defun leh--secret-p ()
  "Whether a password is being read."
  (or (bound-and-true-p read-passwd-mode)
      (and (minibufferp) (boundp 'read-passwd-map)
           (memq read-passwd-map (current-active-maps)))))

(defun leh--special ()
  "Printable ASCII characters that do more than insert themselves."
  (let ((pairs (bound-and-true-p electric-pair-mode)))
    (seq-filter
     (lambda (c)
       (or (not (memq (key-binding (vector c)) leh--insert-commands))
           (and pairs (or (memq (char-syntax c) '(?\( ?\) ?\" ?\$))
                          (memq c '(?\" ?\( ?\) ?\[ ?\] ?{ ?}))))
           (and (bound-and-true-p electric-indent-mode) (memq c electric-indent-chars))
           (and (bound-and-true-p electric-quote-mode) (memq c '(?` ?')))
           (and abbrev-mode (/= (char-syntax c) ?w))))
     (number-sequence 32 126))))

(defun leh--plain-p (beg end)
  "Whether the text from BEG to END is displayed as it is."
  (and (not (save-excursion (goto-char beg) (search-forward "\t" end t)))
       (seq-every-p (lambda (prop)
                      (and (not (get-text-property beg prop))
                           (= end (next-single-property-change beg prop nil end))))
                    '(display invisible composition))
       (not (seq-some (lambda (o)
                        (seq-some (lambda (p) (overlay-get o p))
                                  '(display invisible before-string after-string)))
                      (overlays-in beg (1+ end))))))

(defun leh--hint ()
  "The hint for the selected window, or nil if there is none to give."
  (unless (or buffer-read-only executing-kbd-macro defining-kbd-macro
              (region-active-p) (leh--secret-p)
              (not (eq (window-buffer) (current-buffer)))
              (> (window-hscroll) 0)
              (eq (current-bidi-paragraph-direction) 'right-to-left)
              (get-char-property (point) 'read-only))
    (let* ((special (leh--special))
           (row (save-excursion (vertical-motion 0) (point)))
           (start (max row (field-beginning)))
           (eol (line-end-position))
           (col (- (current-column) (save-excursion (goto-char row) (current-column))))
           (after (string-width (buffer-substring (point) eol)))
           (room (- (window-body-width) col
                    (if (bound-and-true-p display-line-numbers)
                        (+ 2 (line-number-display-width))
                      0)))
           (indent (save-excursion (skip-chars-backward " " start) (= (point) start)))
           ;; With word wrap, the first word of a row goes to the row above if
           ;; it gets shorter.  This is where it ends.
           (word (and word-wrap (> row (line-beginning-position))
                      (save-excursion (goto-char row) (skip-chars-forward "^ " eol) (point)))))
      (when (and word (or (= (point) row) (< (point) word)))
        (unless (memq ?\s special) (push ?\s special)))
      ;; Auto-fill breaks the line after this column.
      (when auto-fill-function
        (setq room (min room (- (+ 2 fill-column) (current-column)))))
      (when (and (< (length special) 95) (< after room) (leh--plain-p start eol)
                 (not (and word (= (point) row) (/= (char-before) ?\s))))
        (concat
         (format "b=%d:a=%d:w=%d:o=%s"
                 (if indent 0
                   (string-width (buffer-substring
                                  (if (and word (> (point) word)) (max start word) start)
                                  (point))))
                 after room
                 (concat (if overwrite-mode "r" "i")
                         (and (memq (key-binding [127]) leh--backspace-commands)
                              (not (and word (<= (point) word)))
                              "b")
                         (and (memq (key-binding [deletechar])
                                    '(delete-forward-char delete-char))
                              (not (and word (<= (point) word)))
                              "d")
                         (and (memq (key-binding [left]) '(left-char backward-char))
                              (memq (key-binding [right]) '(right-char forward-char))
                              "m")))
         (and special
              (concat ":x=" (base64-encode-string (concat special) t))))))))

(defun leh--off ()
  (when (eq (terminal-parameter nil 'leh) 'hinted)
    (set-terminal-parameter nil 'leh 'on)
    (leh--send "-")))

(defun leh--update ()
  "Draw the frame, then send its hint."
  (when (terminal-parameter nil 'leh)
    (condition-case nil
        (let ((hint (with-current-buffer (window-buffer) (leh--hint))))
          (cond
           ((not hint) (leh--off))
           ;; If more input is waiting, that command's frame gets the hint.
           ((and (not (input-pending-p)) (redisplay))
            (set-terminal-parameter nil 'leh 'hinted)
            (leh--send hint))))
      (error (leh--off)))))

(defun leh--reply (_prompt)
  "Read the rest of the terminal's answer."
  (let ((last nil) (c nil))
    (while (and (setq c (read-event nil nil 1))
                (not (or (eq c ?\a) (and (eq last ?\e) (eq c ?\\)))))
      (setq last c)))
  (set-terminal-parameter nil 'leh 'on)
  (run-with-timer 0 nil #'leh--update)
  [])

(defun leh--ask ()
  "Ask the selected frame's terminal for support."
  (unless (or (display-graphic-p) noninteractive)
    (set-terminal-parameter nil 'leh nil)
    (define-key input-decode-map "\e]7600;v=" #'leh--reply)
    (leh--send "?")))

;;;###autoload
(define-minor-mode leh-mode
  "Let the terminal show typing before Emacs has answered."
  :global t :group 'terminals
  (let ((change (if leh-mode #'add-hook #'remove-hook)))
    (funcall change 'post-command-hook #'leh--update)
    (funcall change 'minibuffer-setup-hook #'leh--off)
    (funcall change 'tty-setup-hook #'leh--ask)
    (funcall change 'suspend-hook #'leh--off)
    (funcall change 'suspend-resume-hook #'leh--ask)
    (funcall change 'kill-emacs-hook #'leh--off))
  (if leh-mode
      (leh--ask)
    (leh--off)
    (set-terminal-parameter nil 'leh nil)))

(provide 'leh)
;;; leh.el ends here
