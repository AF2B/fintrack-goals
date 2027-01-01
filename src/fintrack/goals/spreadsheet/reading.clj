(ns fintrack.goals.spreadsheet.reading
  "Reads the goals and the budgets of any spreadsheet. The columns are found by
   their names, on any sheet.

   A layout is what the lines of a sheet share: the sheet, its :header and how
   its :amounts are written."
  (:require
   [borba.railway :as railway]
   [fintrack.goals.check :as check]
   [fintrack.goals.goal :as goal]
   [fintrack.goals.spreadsheet.columns :as columns]
   [fintrack.result :as result]
   [fintrack.table :as table]
   [fintrack.table.amount :as amount]
   [fintrack.table.date :as date]
   [fintrack.table.header :as header]
   [fintrack.table.name :as table-name]
   [fintrack.text :as text]))

(def ^:private unreadable-amount
  "What stands for a cell that cannot be read: no rule accepts it."
  -1)

(def ^:private column-of-field
  "The column of each field that the rules of a goal may refuse."
  {"name"          :name
   "kind"          :kind
   "target_cents"  :target
   "saved_cents"   :saved
   "monthly_cents" :monthly})

;; Failures

(defn- invalid-lines
  [lines]
  (railway/failure :invalid-lines {:lines lines}))

(defn- wrong-file
  "Returns the failure of a problem that is not in one line."
  [reason]
  (invalid-lines [{:sheet "" :line 0 :column reason}]))

(defn- wrong-line
  "Returns the failure of a line. It names each column as the file does, or by
   its usual name when the file does not have it."
  [{:keys [sheet header]}
   row
   wrong-columns]
  (invalid-lines
   (mapv (fn [column]
           {:sheet  (:name sheet)
            :line   (:number row)
            :column (or (header/title-of header (columns/names column))
                        (columns/usual-name column))})
         wrong-columns)))

(defn- gathered
  "Returns every value, or every problem."
  [results]
  (let [failures (filter railway/left? results)]
    (if (empty? failures)
      (vec results)
      (invalid-lines (into [] (mapcat (comp :lines railway/unwrap))
                           failures)))))

;; Cells

(defn- cell-in
  [{:keys [header]}
   column
   row]
  (header/cell-of header (columns/names column) row))

(defn- text-in
  [layout
   column
   row]
  (:text (cell-in layout column row)))

(defn- blank?
  [layout
   columns
   row]
  (every? #(= "" (text-in layout % row)) columns))

(defn- amount-in
  "An empty cell is zero."
  [layout
   column
   row]
  (let [cell (cell-in layout column row)]
    (if (= "" (:text cell))
      0
      (or (amount/parse (:amounts layout) cell)
          unreadable-amount))))

(defn- dates-of
  "Learns how a column writes its dates. It is nil when the sheet does not have
   the column."
  [{:keys [sheet header]} column]
  (some->> (header/position header (columns/names column))
           (date/convention-of sheet)))

(defn- optional-in
  "Reads a cell that may be empty: it is then nil."
  [layout
   column
   row
   parse]
  (let [cell (cell-in layout column row)]
    (when (not= "" (:text cell))
      (or (parse (dates-of layout column) cell)
          :unreadable))))

;; Goals

(defn- goal-row?
  "Tells whether a line is a goal. One without a name and a kind is empty, and
   the one of the total sums the others."
  [layout row]
  (not (or (blank? layout [:name :kind] row)
           (and (columns/total? (text-in layout :name row))
                (blank? layout [:kind :deadline] row)))))

(defn- kind-in
  [layout row]
  (if (header/column? (:header layout) (columns/names :kind))
    (columns/kind-named (text-in layout :kind row))
    goal/usual-kind))

(defn- read-goal
  [layout
   today
   row]
  (let [deadline (optional-in layout :deadline row date/parse-month)
        created  (optional-in layout :created row date/parse)
        checked  (goal/check
                  {:name          (text-in layout :name row)
                   :kind          (kind-in layout row)
                   :target-cents  (amount-in layout :target row)
                   :saved-cents   (amount-in layout :saved row)
                   :monthly-cents (amount-in layout :monthly row)
                   :deadline      deadline})
        wrong    (cond-> []
                   (railway/left? checked)
                   (into (map column-of-field)
                         (:fields (railway/unwrap checked)))

                   (= :unreadable deadline) (conj :deadline)
                   (= :unreadable created)  (conj :created))]
    (if (empty? wrong)
      (assoc checked :created-on (or created today))
      (wrong-line layout row wrong))))

;; Budgets

(defn- budget-row?
  [layout row]
  (not (and (blank? layout [:month] row)
            (or (blank? layout [:category] row)
                (columns/total? (text-in layout :category row))))))

(defn- category-key
  "Keeps a name that has only symbols, such as an emoji."
  [written]
  (let [folded (table-name/fold written)]
    (if (= "" folded)
      (text/strip written)
      folded)))

(defn- categories-by-name
  "Finds a category by its identifier, which the files of FinTrack have, and by
   its name. A removed one gives way to a current one with the same name."
  [known]
  (let [named (fn [categories]
                (for [{:keys [id label]} categories
                      :when              (not= "" label)]
                  [(category-key label) id]))]
    (into {}
          (concat (named (filter :removed known))
                  (named (remove :removed known))
                  (for [{:keys [id]} known]
                    [(category-key id) id])))))

(defn- read-budget
  [layout
   categories
   row]
  (let [month    (date/parse-month (dates-of layout :month)
                                   (cell-in layout :month row))
        category (categories (category-key (text-in layout :category row)))
        limit    (amount-in layout :limit row)
        wrong    (cond-> []
                   (nil? month)                (conj :month)
                   (nil? category)             (conj :category)
                   (not (check/amount? limit)) (conj :limit))]
    (if (empty? wrong)
      {:month month :category category :limit-cents limit}
      (wrong-line layout row wrong))))

;; Sheets

(defn- layout-with
  "Returns the layout of a sheet that has some columns, or nil."
  [sheet
   wanted
   money-columns]
  (when-let [header (header/find-header
                     (fn [found]
                       (every? #(header/column? found (columns/names %))
                               wanted))
                     sheet)]
    {:sheet   sheet
     :header  header
     :amounts (amount/convention-of
               sheet
               (keep #(header/position header (columns/names %))
                     money-columns))}))

(defn- read-rows
  "Reads the lines of a sheet that matter, as a list of the content."
  [layout
   list-name
   matters?
   read-row]
  (result/attempt [items (gathered
                          (into []
                                (comp (filter #(matters? layout %))
                                      (map read-row))
                                (:rows-below (:header layout))))]
    {list-name items}))

(defn- read-sheet
  "Reads a sheet, or returns nil when it is about something else. A budget has a
   month, which no goal has, so it is looked for first."
  [categories
   today
   sheet]
  (if-let [layout (layout-with sheet [:category :month :limit] [:limit])]
    (read-rows layout :budgets budget-row? #(read-budget layout categories %))
    (when-let [layout (layout-with sheet
                                   [:name :target]
                                   [:target :saved :monthly])]
      (read-rows layout :goals goal-row? #(read-goal layout today %)))))

(defn- content-of
  [parts]
  (let [content (apply merge-with into {:goals [] :budgets []} parts)]
    (if (every? empty? (vals content))
      (wrong-file "a planilha não tem metas nem envelopes")
      content)))

(defn read-from
  "Reads the :goals and the :budgets of a file, all of them, or returns the
   failure with every problem.
   - known: the known categories of the owner, removed ones too: a budget must
     have one of them, by name or by identifier
   - today: given to a goal that does not say when it was created
   - content: the whole file, a byte array"
  [known
   today
   content]
  (let [sheets (table/read-sheets content)]
    (if (railway/left? sheets)
      (wrong-file (table/explain (:error (railway/unwrap sheets))))
      (let [categories (categories-by-name known)
            parts      (keep #(read-sheet categories today %) sheets)]
        (if (empty? parts)
          (wrong-file (str "nenhuma aba tem metas (nome e valor alvo) nem"
                           " envelopes (categoria, mês e limite)"))
          (result/attempt [found (gathered parts)]
            (content-of found)))))))
