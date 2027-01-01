(ns fintrack.goals.goal
  "Goals: what a person wants to save, and how close each one is.

   A goal is a map of :name, :kind, :target-cents, :saved-cents, which is never
   above the target, :monthly-cents, which is how much the person intends to
   save every month, and a :deadline, which is a month or nil. One that is
   recorded also has its :id and the day of its creation, :created-on.

   A contribution is money that a person put in a goal: a map of :id, which the
   caller chooses so that repeating it changes nothing, :goal-id, :amount-cents
   and :date."
  (:require
   [borba.railway :as railway]
   [fintrack.calendar :as calendar]
   [fintrack.goals.check :as check]
   [fintrack.money :as money]
   [fintrack.service.fields :as fields]
   [fintrack.text :as text]))

(set! *warn-on-reflection* true)

(def kinds
  "Why a person saves money, in the order of a file."
  ["reserva" "compra" "divida" "investimento"])

(def usual-kind
  "The kind of a goal in a file that does not tell it. The person can change it
   later."
  "compra")

(def ^:private max-name 100)
(def ^:private warning-months
  "When a deadline starts to ask for attention."
  3)
(def ^:private longest-projection
  "It is 50 years: beyond it, a projection means nothing."
  600)
(def ^:private last-payment
  "The payment that the month of the deadline still takes."
  1)
(def ^:private largest-unfinished-share
  "It is 99,9%, the largest share that a page with one decimal does not write as
   100%."
  9990)

;; Reading

(def ^:private no-money (fields/default fields/integer 0))

(def fields
  "The fields of a goal. What is absent stays empty, and the rules of a goal
   report it."
  {:name          (fields/default fields/text "")
   :kind          (fields/optional (fields/reading (set kinds)))
   :target-cents  no-money
   :saved-cents   no-money
   :monthly-cents no-money
   :deadline      (fields/optional fields/month)})

(def draft
  "Reads a new goal, before any check."
  (fields/object fields))

(def change
  "Reads the new content of a goal. It may have the :seen-saved-cents, which is
   the saved amount when the person started to edit. Without it, the new amount
   replaces whatever is recorded."
  (fields/object (assoc fields
                        :seen-saved-cents (fields/optional fields/integer))))

(def contribution-draft
  "Reads how much a person puts in a goal."
  (fields/object {:amount-cents no-money}))

;; Checking

(defn- name?
  "The database keeps every letter but one, which no keyboard writes."
  [^String written]
  (and (not= "" written)
       (neg? (.indexOf written (int 0)))
       (<= (.codePointCount written 0 (.length written)) max-name)))

(defn check
  "Returns the content of a goal, without the spaces around its name, or the
   failure. A past deadline is accepted here: see `check-deadline`.
   - written: a goal, as `draft` reads it"
  [written]
  (let [{:keys [kind target-cents saved-cents monthly-cents] :as goal}
        (update written :name text/strip)]
    (check/accept
     [["name" (name? (:name goal))]
      ["kind" (some? kind)]
      ["target_cents" (check/amount? target-cents)]
      ["saved_cents" (and (<= 0 saved-cents)
                          ;; A target that is not valid is the only problem.
                          (or (<= saved-cents target-cents)
                              (not (check/amount? target-cents))))]
      ["monthly_cents" (check/amount-or-zero? monthly-cents)]]
     goal)))

(defn- times-needed
  "Returns how many times a positive number is needed to reach an amount."
  [amount step]
  (quot (+ amount (dec step)) step))

(defn- divide-up
  "Divides an amount into equal parts. It rounds up: rounding down would leave
   the last cents behind."
  [amount parts]
  (times-needed amount parts))

(def ^:private schedule (juxt :deadline :monthly-cents :target-cents))

(defn check-deadline
  "Refuses a deadline that is already past, and a monthly amount above what the
   deadline asks for. A person who only changes another field of a late goal is
   not asked to move the deadline.
   - current: the month when the change is made
   - previous: the goal before the change, or nil
   - goal: the goal after it"
  [current
   previous
   goal]
  (let [{:keys [deadline monthly-cents target-cents]} goal]
    (when (and deadline
               (not (and previous (= (schedule previous) (schedule goal)))))
      (let [left (calendar/months-between current deadline)]
        (cond
          (neg? left)
          (check/invalid ["deadline"])

          (and (pos? left)
               (> monthly-cents (divide-up target-cents left)))
          (check/invalid ["monthly_cents"]))))))

;; Contributions

(defn- remaining-of
  [{:keys [target-cents saved-cents]}]
  (- target-cents saved-cents))

(defn accept
  "Returns how much of a contribution the goal still takes, or the failure. What
   passes the target is left out.
   - goal: the goal
   - amount: the amount, in cents"
  [goal amount]
  (let [accepted (min amount (remaining-of goal))]
    (cond
      (not (check/amount? amount)) (check/invalid ["amount_cents"])
      (zero? accepted)             (railway/failure :goal-completed)
      :else                        accepted)))

;; Progress

(defn- share-of
  "Returns how much of the target is saved. Only what is complete reaches the
   whole: the rounding must not hide what is missing."
  [saved target]
  (let [share (money/share saved target)]
    (if (< saved target)
      (min largest-unfinished-share share)
      share)))

(defn- projection-of
  "Returns when the last payment is, or nil. A payment that completes the goal
   in the month of its deadline is the one of this month."
  [current
   months-left
   payments]
  (cond
    (nil? payments)                   nil
    (and (some-> months-left zero?)
         (<= payments last-payment))  current
    (<= payments longest-projection) (calendar/add-months current payments)
    :else                             nil))

(defn- status-of
  "Compares months, not days: a goal has until the end of the month of its
   deadline."
  [remaining
   months-left
   payments]
  (cond
    (zero? remaining)                        "completed"
    (nil? months-left)                       "in_progress"
    (neg? months-left)                       "overdue"
    (and payments
         (> payments
            (max months-left last-payment))) "at_risk"
    (<= months-left warning-months)          "attention"
    :else                                    "in_progress"))

(defn progress-of
  "Returns a goal with everything that derives from it in a month: what is
   missing, its share, the months left, which are negative after the deadline,
   the month when the monthly amount completes it, what completes it in time,
   and how it is going.
   - current: the month
   - goal: the goal"
  [current goal]
  (let [{:keys [deadline monthly-cents target-cents saved-cents]} goal
        remaining   (remaining-of goal)
        months-left (some->> deadline (calendar/months-between current))
        payments    (when (pos? monthly-cents)
                      (times-needed remaining monthly-cents))]
    (assoc goal
           :remaining-cents        remaining
           :progress-bp            (share-of saved-cents target-cents)
           :months-left            months-left
           :projected-month        (projection-of current months-left payments)
           :required-monthly-cents (if (some-> months-left pos?)
                                     (divide-up remaining months-left)
                                     remaining)
           :status                 (status-of remaining months-left payments))))

(defn- asked-now
  "Returns what a goal still asks for in this month: the rest of its monthly
   amount, and never more than what is missing. A goal without a monthly amount
   asks for nothing."
  [received {:keys [remaining-cents monthly-cents]}]
  (min remaining-cents (max 0 (- monthly-cents received))))

(defn summarize
  "Returns the totals of many goals. A completed goal takes no more money, so
   its monthly amount does not count.
   - received: a map from the identifier of a goal to what it already received
     in the current month
   - goals: the goals, as `progress-of` returns them"
  [received goals]
  (let [sum-of (fn [field items] (money/total (map field items)))
        open   (remove (comp #{"completed"} :status) goals)
        target (sum-of :target-cents goals)
        saved  (sum-of :saved-cents goals)]
    {:count                 (count goals)
     :completed             (- (count goals) (count open))
     :at-risk               (count (filter (comp #{"at_risk" "overdue"} :status)
                                           goals))
     :target-cents          target
     :saved-cents           saved
     :remaining-cents       (sum-of :remaining-cents goals)
     :monthly-cents         (sum-of :monthly-cents open)
     :left-this-month-cents (sum-of #(asked-now (received (:id %) 0) %) goals)
     :progress-bp           (share-of saved target)}))
