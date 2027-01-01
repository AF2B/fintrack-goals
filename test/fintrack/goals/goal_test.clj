(ns fintrack.goals.goal-test
  (:require
   [borba.railway :as railway]
   [clojure.test :refer [are deftest is testing]]
   [clojure.test.check.clojure-test :as check]
   [clojure.test.check.generators :as gen]
   [clojure.test.check.properties :as prop]
   [fintrack.calendar :as calendar]
   [fintrack.goals.goal :as goal]
   [fintrack.identifier :as identifier]
   [fintrack.money :as money]
   [fintrack.service.fields :as fields]))

(def ^:private current (calendar/parse-month "2026-04"))

(defn- plan
  "Returns a goal with these amounts and this deadline, which may be nil."
  [target
   saved
   monthly
   deadline]
  {:name          "Viagem"
   :kind          "compra"
   :target-cents  target
   :saved-cents   saved
   :monthly-cents monthly
   :deadline      (calendar/parse-month deadline)})

(defn- progress
  [target
   saved
   monthly
   deadline]
  (goal/progress-of current
                    (assoc (plan target saved monthly deadline)
                           :id identifier/nobody
                           :created-on (calendar/parse-date "2026-04-15"))))

(defn- refused-of
  "Returns the fields that a failure names, or its error when it names none."
  [result]
  (when (railway/left? result)
    (let [{:keys [error fields]} (railway/unwrap result)]
      (or fields error))))

(deftest every-kind-reads-back
  (let [kind-in #(:kind (goal/draft {:kind %}))]
    (doseq [kind goal/kinds]
      (is (= kind (kind-in kind))))
    (is (fields/wrong? (goal/draft {:kind "x"})))))

(deftest status-of-a-goal
  (are [situation saved monthly deadline expected]
       (testing situation
         (= expected (:status (progress 100000 saved monthly deadline))))
    "completed" 100000 0 "2026-01" "completed"
    "without deadline" 0 100 nil "in_progress"
    "after the month of the deadline" 0 100000 "2026-03" "overdue"
    "in the month of the deadline" 0 0 "2026-04" "attention"
    "in that month, with enough" 0 100000 "2026-04" "attention"
    "in that month, one cent short" 0 99999 "2026-04" "at_risk"
    "in the month before, with enough" 0 100000 "2026-05" "attention"
    "too slow" 0 1000 "2026-12" "at_risk"
    "close and in time" 0 50000 "2026-06" "attention"
    "far and in time" 0 50000 "2026-12" "in_progress"))

(deftest a-projection-and-its-totals
  (let [found (progress 100000 25000 20000 "2026-07")]
    (is (= {:remaining-cents        75000
            :progress-bp            2500
            :months-left            3
            :projected-month        (calendar/parse-month "2026-08")
            :required-monthly-cents 25000}
           (select-keys found
                        [:remaining-cents :progress-bp :months-left
                         :projected-month :required-monthly-cents])))
    (is (= {:count                 1
            :completed             0
            :at-risk               1
            :target-cents          100000
            :saved-cents           25000
            :remaining-cents       75000
            :monthly-cents         20000
            :left-this-month-cents 20000
            :progress-bp           2500}
           (goal/summarize {} [found])))))

(deftest the-month-of-the-deadline-takes-its-own-payment
  (are [monthly expected]
       (= (calendar/parse-month expected)
          (:projected-month (progress 100000 0 monthly "2026-04")))
    100000 "2026-04"
    150000 "2026-04"
    99999  "2026-06"))

(deftest only-what-is-complete-reaches-the-whole
  (are [saved expected]
       (let [found (progress 1000000 saved 0 nil)]
         (= expected
            (:progress-bp found)
            (:progress-bp (goal/summarize {} [found]))))
    1000000 10000
    999960  9990
    999600  9990
    998000  9980
    0       0))

(deftest a-projection-beyond-reason-is-absent
  (let [found (progress money/max-amount 0 1 "2026-07")]
    (is (nil? (:projected-month found)))
    (is (= "at_risk" (:status found)))))

(deftest a-completed-goal-asks-for-no-more-money
  (is (= {:monthly-cents         50
          :remaining-cents       600
          :completed             1
          :left-this-month-cents 50}
         (select-keys (goal/summarize {}
                                      [(progress 1000 1000 300 nil)
                                       (progress 1000 400 50 nil)])
                      [:monthly-cents :remaining-cents :completed
                       :left-this-month-cents]))))

(deftest a-month-asks-only-for-what-it-did-not-receive
  (are [saved received monthly expected]
       (= expected
          (:left-this-month-cents
           (goal/summarize {identifier/nobody received}
                           [(progress 1000 saved monthly nil)])))
    0   0   300 300
    200 200 300 100
    500 500 300 0
    900 200 300 100
    950 100 300 50
    0   0   0   0))

(deftest every-invalid-field-is-told
  (is (= ["name" "kind" "target_cents" "saved_cents" "monthly_cents"]
         (refused-of (goal/check {:name          " "
                                  :kind          nil
                                  :target-cents  0
                                  :saved-cents   -1
                                  :monthly-cents -1
                                  :deadline      nil})))))

(deftest a-deadline-must-be-possible
  (let [late     (plan 100000 0 1000 "2026-01")
        open     (plan 100000 0 1000 nil)
        refusing (fn [previous written]
                   (refused-of (goal/check-deadline current previous written)))]
    (is (= ["deadline"] (refusing nil late)))
    (is (nil? (refusing late (plan 100000 5 1000 "2026-01"))))
    (is (nil? (refusing late open)))
    (is (= ["deadline"] (refusing open late)))
    (is (nil? (refusing nil (plan 100000 0 33334 "2026-07"))))
    (is (= ["monthly_cents"] (refusing nil (plan 100000 0 33335 "2026-07"))))))

;; Properties

(def ^:private genuine-target (gen/choose 1 1000000))

(check/defspec a-contribution-never-passes-the-target 200
  (prop/for-all [[target saved] (gen/let [target genuine-target
                                          saved  (gen/choose 0 target)]
                                  [target saved])
                 amount         (gen/choose 0 1000000)]
    (let [result (goal/accept (plan target saved 0 nil) amount)]
      (cond
        (zero? amount)   (= ["amount_cents"] (refused-of result))
        (= saved target) (= :goal-completed (refused-of result))
        :else            (= (min amount (- target saved)) result)))))

(check/defspec the-required-amount-is-the-least-that-completes-the-goal 200
  (prop/for-all [target genuine-target
                 months (gen/choose 1 240)]
    (let [deadline (str (calendar/add-months current months))
          required (:required-monthly-cents (progress target 0 0 deadline))]
      (and (>= (* required months) target)
           (< (* (dec required) months) target)))))
