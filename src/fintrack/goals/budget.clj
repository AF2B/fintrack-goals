(ns fintrack.goals.budget
  "Budgets: how much a person intends to spend in each category during a month.

   A budget is a map of :month, :category and :limit-cents. A known category is
   one of the ledger: a map of :id, :label, :icon, :income, which is true for
   one that is only for money that comes in, and :removed. The spending of a
   month is a map from a category to what went to it."
  (:require
   [fintrack.goals.check :as check]
   [fintrack.money :as money]
   [fintrack.service.fields :as fields]))

(def usual-months
  "How many months tell what is usual: enough to soften an odd one, and few
   enough to follow a change of habits."
  3)

(def ^:private warning-share
  "How much of a budget may go before it asks for attention: 85%."
  8500)

(def draft
  "Reads the limit of a budget. Zero removes it."
  (fields/object {:limit-cents (fields/default fields/integer 0)}))

(defn in-use
  "Returns the categories that a new budget may have, as a set.
   - known: the known categories"
  [known]
  (into #{} (comp (remove :removed) (map :id)) known))

(defn check-category
  "Refuses a category that the owner does not have, or removed.
   - known: the known categories
   - category: the category"
  [known category]
  (when-not (contains? (in-use known) category)
    (check/invalid ["category"])))

;; What a person sees

(defn- status-of
  [limit
   spent
   used-bp]
  (cond
    (nil? limit)              "none"
    (> spent limit)           "over"
    (> used-bp warning-share) "warning"
    :else                     "ok"))

(defn- usage-of
  "Compares a category with its budget. What remains is negative when more than
   the limit was spent."
  [{:keys [income] :as category}
   limit
   spent]
  (let [used-bp (if limit (money/share spent limit) 0)]
    {:category        (cond-> (select-keys category [:id :label :icon])
                        income (assoc :income true))
     :limit-cents     (or limit 0)
     :spent-cents     spent
     :remaining-cents (if limit (- limit spent) 0)
     :used-bp         used-bp
     :status          (status-of limit spent used-bp)}))

(defn usages
  "Compares the budgets of a month with what was spent. A category that was
   removed, or that is only for income, is shown only while it has a budget.
   - budgets: the budgets of the month
   - known: the known categories, in the order to show
   - spending: the spending of the month"
  [budgets
   known
   spending]
  (let [limits (into {} (map (juxt :category :limit-cents)) budgets)]
    (into []
          (keep (fn [{:keys [id income removed] :as category}]
                  (let [limit (limits id)]
                    (when (or limit (not (or removed income)))
                      (usage-of category limit (spending id 0))))))
          known)))

(defn summarize
  "Returns the budgets of a month added up. What is spent counts only the
   categories with a budget; :unplanned-cents is what went to the other ones.
   - budgets: the budgets of the month
   - spending: the spending of the month"
  [budgets spending]
  (let [limit (money/total (map :limit-cents budgets))
        spent (money/total (map #(spending (:category %) 0) budgets))]
    {:limit-cents     limit
     :spent-cents     spent
     :remaining-cents (- limit spent)
     :used-bp         (money/share spent limit)
     :unplanned-cents (- (money/total (vals spending)) spent)}))

(defn usual
  "Returns what a person spends in a common month: how many :months it comes
   from and the average of each of the :categories. A month without any spending
   is from before the person used the ledger, and does not count. Cents that do
   not divide are left out.
   - spendings: the spending of each month"
  [spendings]
  (let [known (filter seq spendings)
        size  (count known)]
    {:months     size
     :categories (into []
                       (map (fn [[category total]]
                              {:category      category
                               :average-cents (quot total size)}))
                       (sort-by key (apply merge-with + known)))}))
