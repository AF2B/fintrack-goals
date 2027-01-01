(ns fintrack.goals.api.budgets
  "The budgets of each month, beside what was spent."
  (:require
   [borba.handlers.registry :as registry]
   [fintrack.calendar :as calendar]
   [fintrack.goals.api.common :as common]
   [fintrack.goals.budget :as budget]
   [fintrack.goals.check :as check]
   [fintrack.goals.store :as store]
   [fintrack.result :as result]
   [fintrack.service.fields :as fields]
   [fintrack.service.http :as http])
  (:import
   (java.time YearMonth)))

(set! *warn-on-reflection* true)

(defmethod registry/handler :goals.budget/of-month
  [_ {:keys [database ledger]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt
      [month      (common/month-of request)
       ;; The ledger answers while the database does.
       asked      (let [known    (future ((:categories ledger) request))
                        spending (future ((:spending ledger) request month))]
                    {:known    known
                     :spending spending
                     :budgets  (store/budgets-of-month database owner month)})
       categories @(:known asked)
       spending   @(:spending asked)]
       (let [budgets (:budgets asked)]
         (http/ok {:month   month
                   :budgets (budget/usages budgets categories spending)
                   :summary (budget/summarize budgets spending)}))))))

(defn- months-before
  "Returns the months that tell what is usual, without the ones before the first
   year that the calendar accepts."
  [month]
  (keep (fn [distance]
          (let [^YearMonth before (calendar/add-months month (- distance))]
            (calendar/make-month (.getYear before) (.getMonthValue before))))
        (range 1 (inc budget/usual-months))))

(defmethod registry/handler :goals.budget/usual
  [_ {:keys [ledger]}]
  (common/owned
   (fn [request]
     (result/attempt
      [month     (common/month-of request)
       spendings (result/attempt-all
                  deref
                  (mapv #(future ((:spending ledger) request %))
                        (months-before month)))]
       (http/ok (budget/usual spendings))))))

(defn- check-budget
  "Returns nil, or the failure. A person may always remove the budget of a
   category that is gone."
  [ledger
   request
   {:keys [category limit-cents]}]
  (cond
    (zero? limit-cents)
    nil

    (not (check/amount? limit-cents))
    (check/invalid ["limit_cents"])

    :else
    (result/attempt [known ((:categories ledger) request)]
      (budget/check-category known category))))

(defmethod registry/handler :goals.budget/set
  [_ {:keys [database ledger]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt
      [month    (common/month-of request)
       category (http/path request :category fields/category)
       written  (http/body request budget/draft)
       one      (assoc written :month month :category category)
       _        (check-budget ledger request one)]
       (common/done (store/set-budget! database owner one))))))

(defmethod registry/handler :goals.budget/copy
  [_ {:keys [database ledger]}]
  (common/owned
   (fn [{:keys [owner] :as request}]
     (result/attempt [month (common/month-of request)
                      known ((:categories ledger) request)]
       (common/done (store/copy-budgets! database
                                         owner
                                         month
                                         (budget/in-use known)))))))
