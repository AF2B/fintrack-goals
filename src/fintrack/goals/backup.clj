(ns fintrack.goals.backup
  "Everything that the service keeps about an owner: lists of :goals,
   :contributions and :budgets. Restoring a backup brings back exactly the state
   that it was taken from."
  (:require
   [borba.railway :as railway]
   [fintrack.goals.check :as check]
   [fintrack.goals.goal :as goal]
   [fintrack.identifier :as identifier]
   [fintrack.service.fields :as fields]))

(defn- listed
  [item]
  (fields/default (fields/many (fields/object item)) []))

(def ^:private no-money (fields/default fields/integer 0))

(def draft
  "Reads a backup, before any check."
  (fields/object
   {:goals         (listed (assoc goal/fields
                                  :id (fields/optional fields/identifier)
                                  :created-on (fields/optional fields/date)))
    :contributions (listed {:id           (fields/optional fields/identifier)
                            :goal-id      (fields/optional fields/identifier)
                            :amount-cents no-money
                            :date         (fields/optional fields/date)})
    :budgets       (listed {:month       (fields/optional fields/month)
                            :category    (fields/optional fields/category)
                            :limit-cents no-money})}))

(defn- named?
  "The identifier made of zeros names nothing."
  [id]
  (and id (not= identifier/nobody id)))

(defn- check-goal
  "Returns a goal without what is around its name, or nil. One whose identifier
   came before is not valid."
  [before {:keys [id created-on] :as written}]
  (when (and (named? id) created-on (not (before id)))
    (let [checked (goal/check written)]
      (when-not (railway/left? checked)
        checked))))

(defn- check-goals
  [goals]
  (let [before (reductions (fn [seen {:keys [id]}] (cond-> seen id (conj id)))
                           #{}
                           goals)]
    (mapv check-goal before goals)))

(defn- contribution?
  [known {:keys [id goal-id amount-cents date]}]
  (and (named? id) (known goal-id) date (check/amount? amount-cents)))

(defn- budget?
  [{:keys [month category limit-cents]}]
  (and month category (check/amount? limit-cents)))

(defn- problems
  "Returns the place of each item that is not valid, such as goals[3]."
  [list-name items]
  (keep-indexed (fn [place item]
                  (when-not item
                    (str list-name "[" place "]")))
                items))

(defn check
  "Returns a backup whose every item is valid, or the failure with the place of
   each one that is not.
   - written: a backup, as `draft` reads it"
  [written]
  (let [{:keys [goals contributions budgets]} written
        known         (into #{} (keep :id) goals)
        valid-goals   (check-goals goals)
        names-invalid (concat
                       (problems "goals" valid-goals)
                       (problems "contributions"
                                 (map #(contribution? known %) contributions))
                       (problems "budgets" (map budget? budgets)))]
    (if (seq names-invalid)
      (check/invalid names-invalid)
      (assoc written :goals valid-goals))))
