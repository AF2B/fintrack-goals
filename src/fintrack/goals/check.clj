(ns fintrack.goals.check
  "What the rules of every input have in common. A failure has the names of the
   fields, never their values: they may be personal."
  (:require
   [borba.railway :as railway]
   [fintrack.money :as money]))

(defn invalid
  "Returns the failure that names fields.
   - names: the names of the fields that are not valid"
  [names]
  (railway/failure :invalid {:fields (vec names)}))

(defn accept
  "Returns a value whose every field is valid, or the failure.
   - rules: pairs of the name of a field and whether it is valid
   - value: the value"
  [rules value]
  (let [names (into [] (comp (remove second) (map first)) rules)]
    (if (empty? names)
      value
      (invalid names))))

(defn amount?
  "Tells whether an amount is above zero, and within what the database keeps.
   - amount: an amount in cents"
  [amount]
  (and (pos? amount)
       (<= amount money/max-amount)))

(defn amount-or-zero?
  "Tells whether an amount is zero or a valid one.
   - amount: an amount in cents"
  [amount]
  (or (zero? amount)
      (amount? amount)))
