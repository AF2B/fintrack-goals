(ns fintrack.goals.budget-test
  (:require
   [borba.railway :as railway]
   [clojure.test :refer [are deftest is testing]]
   [fintrack.calendar :as calendar]
   [fintrack.category :as category]
   [fintrack.goals.budget :as budget]))

(def ^:private food "custom-00000000-0000-0001-0000-000000000001")
(def ^:private rent "custom-00000000-0000-0001-0000-000000000002")
(def ^:private trips "custom-00000000-0000-0001-0000-000000000003")

(defn- known
  [id]
  {:id id :label "Categoria" :icon "" :income false :removed false})

(defn- limited
  [id limit]
  {:month       (calendar/parse-month "2026-04")
   :category    id
   :limit-cents limit})

(defn- summary
  [limit spent remaining used unplanned]
  {:limit-cents     limit
   :spent-cents     spent
   :remaining-cents remaining
   :used-bp         used
   :unplanned-cents unplanned})

(deftest status-of-a-budget
  (are [situation limit spent expected]
       (testing situation
         (= [expected]
            (map :status
                 (budget/usages (if (pos? limit) [(limited food limit)] [])
                                [(known food)]
                                {food spent}))))
    "without a limit" 0 5000 "none"
    "nothing spent" 10000 0 "ok"
    "at 85%" 10000 8500 "ok"
    "above 85%" 10000 8501 "warning"
    "all of it" 10000 10000 "warning"
    "one cent over" 10000 10001 "over"))

(deftest nobody-limits-how-much-salary-may-come-in
  (is (= []
         (filter (comp :income :category)
                 (budget/usages [] category/builtins {})))))

(deftest a-removed-category-is-shown-only-with-a-budget
  (let [removed (mapv #(assoc (known %) :removed true) [food rent])]
    (is (= [food]
           (map (comp :id :category)
                (budget/usages [(limited food 1)] removed {}))))
    (is (railway/left? (budget/check-category removed food)))
    (is (railway/left? (budget/check-category removed category/other)))
    (is (nil? (budget/check-category [(known food)] food)))))

(deftest the-totals-add-up-to-all-that-was-spent
  (let [spending {food 12000 trips 500}]
    (is (= (summary 40000 12000 28000 3000 500)
           (budget/summarize [(limited food 10000) (limited rent 30000)]
                             spending)))
    (is (= (summary 0 0 0 0 12500) (budget/summarize [] spending)))
    (is (= (summary 0 0 0 0 0) (budget/summarize [] {})))))

(deftest what-is-usual-is-the-average-of-the-months-in-use
  (is (= {:months     2
          :categories [{:category food :average-cents 1500}
                       {:category rent :average-cents 250}]}
         (budget/usual [{food 1000} {} {food 2001 rent 500}])))
  (is (= {:months 0 :categories []} (budget/usual []))))
