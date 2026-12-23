;;; leh-test.el --- emacs -Q --batch -l leh.el -l leh-test.el -f ert-run-tests-batch-and-exit  -*- lexical-binding: t; -*-
(require 'ert)
(require 'elec-pair)

(defmacro leh-test (text &rest body)
  (declare (indent 1))
  `(let ((electric-indent-mode nil) (b (generate-new-buffer "t")))
     (unwind-protect
         (save-window-excursion
           (switch-to-buffer b)
           (insert ,text)
           ,@body)
       (kill-buffer b))))

(defun leh-test-special (hint)
  (if (string-match ":x=\\(.*\\)" hint) (base64-decode-string (match-string 1 hint)) ""))

(ert-deftest leh-plain ()
  (leh-test "abc" (backward-char)
    (should (string-prefix-p "b=2:a=1:" (leh--hint)))
    (should (equal "" (leh-test-special (leh--hint))))))
(ert-deftest leh-wide () (leh-test "日本" (should (string-prefix-p "b=4:a=0:" (leh--hint)))))
(ert-deftest leh-indent () (leh-test "  " (should (string-prefix-p "b=0:a=0:" (leh--hint)))))
(ert-deftest leh-read-only () (leh-test "abc" (setq buffer-read-only t) (should-not (leh--hint))))
(ert-deftest leh-tab () (leh-test "a\tb" (should-not (leh--hint))))
(ert-deftest leh-overlay ()
  (leh-test "abc" (overlay-put (make-overlay 4 4) 'after-string "ghost") (should-not (leh--hint))))
(ert-deftest leh-pairs ()
  (leh-test "abc" (let ((electric-pair-mode t))
    (should (string-search "(" (leh-test-special (leh--hint)))))))
(ert-deftest leh-commands () (leh-test "abc" (special-mode) (should-not (leh--hint))))
(ert-deftest leh-overwrite () (leh-test "abc" (overwrite-mode 1) (should (string-search ":o=r" (leh--hint)))))
