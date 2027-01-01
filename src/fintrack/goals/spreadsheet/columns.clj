(ns fintrack.goals.spreadsheet.columns
  "The names of the columns and of the kinds in the spreadsheets that people
   have, which are in spreadsheet.edn. A column is what it is for, such as
   :deadline."
  (:require
   [clojure.edn :as edn]
   [clojure.java.io :as io]
   [fintrack.table.name :as table-name]))

(def ^:private known
  (-> "fintrack/goals/spreadsheet.edn" io/resource slurp edn/read-string))

(def ^:private kinds
  (into {}
        (for [[kind words] (:kinds known)
              word         words]
          [word kind])))

(def ^:private totals (set (:totals known)))

(defn names
  "Returns every name that a column may have.
   - column: what the column is for"
  [column]
  (get-in known [:columns column :names]))

(defn usual-name
  "Returns how the files of FinTrack name a column.
   - column: what the column is for"
  [column]
  (get-in known [:columns column :usual]))

(defn kind-named
  "Returns the kind of a goal by what people call it, or nil.
   - written: the word"
  [written]
  (kinds (table-name/fold written)))

(defn total?
  "Tells whether a word names the line that sums the others.
   - written: the word"
  [written]
  (contains? totals (table-name/fold written)))
