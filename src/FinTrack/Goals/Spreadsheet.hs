-- | Writes the goals and the budgets in a file of Excel, which the reader accepts back.
module FinTrack.Goals.Spreadsheet
  ( write
  )
where

import Data.ByteString.Lazy (LazyByteString)
import FinTrack.Calendar qualified as Calendar
import FinTrack.Category qualified as Category
import FinTrack.Goals.Budget (Budget (..))
import FinTrack.Goals.Goal (Goal (..))
import FinTrack.Goals.Goal qualified as Goal
import FinTrack.Goals.Spreadsheet.Columns (Column (..))
import FinTrack.Goals.Spreadsheet.Columns qualified as Columns
import FinTrack.Table.Writing (CellOut (..), SheetOut (..), workbook)

-- | Creates a file with a sheet of goals and a sheet of budgets.
write :: [Goal] -> [Budget] -> LazyByteString
write goals budgets = workbook [goalsSheet goals, budgetsSheet budgets]

goalsSheet :: [Goal] -> SheetOut
goalsSheet goals =
  SheetOut
    { name = "Metas"
    , widths = map (const columnWidth) headings
    , rows = headings : zipWith line [1 ..] goals
    }
 where
  headings =
    [ Heading "#"
    , plain Columns.name
    , plain Columns.kind
    , inReais Columns.target
    , inReais Columns.saved
    , inReais Columns.monthly
    , plain Columns.deadline
    , plain Columns.created
    ]
  line number goal =
    [ Count number
    , Label goal.plan.name
    , Label (Goal.kindCode goal.plan.kind)
    , Amount goal.plan.target
    , Amount goal.plan.saved
    , Amount goal.plan.monthly
    , Label (maybe "" Calendar.renderMonth goal.plan.deadline)
    , Label (Calendar.renderDate goal.createdOn)
    ]

budgetsSheet :: [Budget] -> SheetOut
budgetsSheet budgets =
  SheetOut
    { name = "Envelopes"
    , widths = map (const columnWidth) headings
    , rows = headings : zipWith line [1 ..] budgets
    }
 where
  headings = [Heading "#", plain Columns.category, plain Columns.month, inReais Columns.limit]
  line number budget =
    [ Count number
    , Label (Category.code budget.category)
    , Label (Calendar.renderMonth budget.month)
    , Amount budget.limit
    ]

columnWidth :: Int
columnWidth = 22

plain :: Column -> CellOut
plain column = Heading column.usual

-- | The reader ignores what is in parentheses.
inReais :: Column -> CellOut
inReais column = Heading (column.usual <> " (R$)")
