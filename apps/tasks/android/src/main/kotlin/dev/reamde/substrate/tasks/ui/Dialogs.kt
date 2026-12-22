package dev.reamde.substrate.tasks.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import dev.reamde.substrate.kit.bridge.ConfirmationPresentation
import dev.reamde.substrate.kit.bridge.ProblemPresentation
import dev.reamde.substrate.kit.ui.KitSpacing
import dev.reamde.substrate.kit.ui.ProblemBox
import dev.reamde.substrate.tasks.bridge.Confirmation
import dev.reamde.substrate.tasks.bridge.ListNamingWords
import dev.reamde.substrate.tasks.bridge.TasksApp

/** The question asked before something is given up: deleting a list and its tasks, and where the lists inside it go. */
@Composable
internal fun ConfirmationDialog(confirmation: ConfirmationPresentation<Confirmation>, actions: TasksActions) {
    AlertDialog(
        onDismissRequest = { actions.send(TasksApp.Command.DismissConfirmation) },
        title = { Text(confirmation.title) },
        text = { Text(confirmation.message) },
        confirmButton = {
            TextButton(onClick = { actions.send(TasksApp.Command.Confirm) }) {
                Text(confirmation.confirm, color = MaterialTheme.colorScheme.error)
            }
        },
        dismissButton = { TextButton(onClick = { actions.send(TasksApp.Command.DismissConfirmation) }) { Text(confirmation.cancel) } },
    )
}

/** A problem the app reports, in kit-ui's words box, until the owner dismisses it. */
@Composable
internal fun ProblemDialog(problem: ProblemPresentation, dismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = dismiss,
        text = { ProblemBox(problem) },
        confirmButton = { TextButton(onClick = dismiss) { Text("OK") } },
    )
}

/**
 * A list being named: a new one, at the top or inside the list `inside` names by id (`note` says so), or one renamed. What is typed is the field's until it is
 * sent.
 */
data class ListNaming(val id: String?, val name: String, val inside: String? = null, val note: String? = null)

/** The question that names a list, in the presentation's words; a new list inside another says where it goes in place of what a name is. */
@Composable
internal fun ListNamingDialog(naming: ListNaming, words: ListNamingWords, dismiss: () -> Unit, actions: TasksActions) {
    var name by remember(naming) { mutableStateOf(naming.name) }
    val add = naming.id == null
    AlertDialog(
        onDismissRequest = dismiss,
        title = { Text(if (add) words.newTitle else words.renameTitle) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(KitSpacing.medium)) {
                Text(naming.note ?: words.message)
                OutlinedTextField(value = name, onValueChange = { name = it }, label = { Text(words.field) }, singleLine = true)
            }
        },
        confirmButton = {
            TextButton(
                onClick = {
                    val id = naming.id
                    val inside = naming.inside
                    actions.send(
                        when {
                            id != null -> TasksApp.Command.RenameList(id, name)
                            inside != null -> TasksApp.Command.CreateListInside(inside, name)
                            else -> TasksApp.Command.CreateList(name)
                        }
                    )
                    dismiss()
                }
            ) {
                Text(if (add) words.add else words.rename)
            }
        },
        dismissButton = { TextButton(onClick = dismiss) { Text(words.cancel) } },
    )
}
