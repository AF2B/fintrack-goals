(ns fintrack.goals.spreadsheet
  "Writes the goals and the budgets in a file of Excel, which the reader accepts
   back."
  (:require
   [fintrack.goals.spreadsheet.columns :as columns]
   [fintrack.table.writing :as writing]))

(def ^:private column-width "In letters." 22)

(def ^:private in-reais
  "The columns with amounts."
  #{:target :saved :monthly :limit})

(defn- heading
  "The reader ignores what is in parentheses."
  [column]
  [:heading (str (columns/usual-name column)
                 (when (in-reais column) " (R$)"))])

(defn- sheet
  "Returns a sheet with a line for each item, after its number."
  [sheet-name
   columns
   cells-of
   items]
  (let [headings (into [[:heading "#"]] (map heading) columns)]
    {:name   sheet-name
     :widths (mapv (constantly column-width) headings)
     :rows   (into [headings]
                   (map-indexed (fn [place item]
                                  (into [[:count (inc place)]]
                                        (cells-of item))))
                   items)}))

(defn- goal-cells
  [{:keys [kind target-cents saved-cents monthly-cents deadline created-on]
    :as   goal}]
  [[:label (:name goal)]
   [:label kind]
   [:amount target-cents]
   [:amount saved-cents]
   [:amount monthly-cents]
   [:label (str deadline)]
   [:label (str created-on)]])

(defn- budget-cells
  [{:keys [category month limit-cents]}]
  [[:label category]
   [:label (str month)]
   [:amount limit-cents]])

(defn write
  "Returns a file, a byte array, with a sheet of goals and a sheet of budgets.
   - goals: the goals, in the order to write
   - budgets: the budgets, in the order to write"
  [goals budgets]
  (writing/workbook
   [(sheet "Metas"
           [:name :kind :target :saved :monthly :deadline :created]
           goal-cells
           goals)
    (sheet "Envelopes" [:category :month :limit] budget-cells budgets)]))
