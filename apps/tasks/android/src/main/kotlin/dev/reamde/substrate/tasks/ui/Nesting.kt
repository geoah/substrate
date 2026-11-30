package dev.reamde.substrate.tasks.ui

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsPropertyReceiver
import androidx.compose.ui.semantics.collapse
import androidx.compose.ui.semantics.expand
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.reamde.substrate.tasks.bridge.StepAction
import dev.reamde.substrate.tasks.bridge.TasksApp

/** How far a row is drawn in for each step of its `indent`, which the presentation caps so a deep tree still fits a phone. */
internal fun indentOf(steps: Long): Dp = 16.dp * steps.toInt()

/**
 * A row's disclosure: the chevron that shows or hides what is drawn under it, read aloud in the presentation's words ("Hide steps") with its state, as TalkBack
 * reads any control that expands.
 */
@Composable
internal fun Disclosure(expanded: Boolean, words: String, toggle: () -> Unit) {
    IconButton(onClick = toggle, modifier = Modifier.semantics { stateDescription = if (expanded) "Expanded" else "Collapsed" }) {
        Icon(
            if (expanded) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
            contentDescription = words,
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/** The row's own expand or collapse action, so a screen reader offers it on the row as well as on its chevron. */
internal fun SemanticsPropertyReceiver.disclosure(expanded: Boolean?, words: String?, toggle: () -> Unit) {
    when (expanded) {
        true ->
            collapse(words) {
                toggle()
                true
            }
        false ->
            expand(words) {
                toggle()
                true
            }
        null -> Unit
    }
}

/** A task's Add Step, Indent Task or Outdent Task as the command that does it. */
internal fun command(action: StepAction, task: String): TasksApp.Command =
    when (action) {
        StepAction.AddStep -> TasksApp.Command.AddStep(task)
        StepAction.Indent -> TasksApp.Command.Indent(task)
        StepAction.Outdent -> TasksApp.Command.Outdent(task)
    }

/** A list's record id, from the path a row or a choice names it by: the commands that move or create lists take the id. */
internal fun listID(path: String): String = path.substringAfterLast('/')
